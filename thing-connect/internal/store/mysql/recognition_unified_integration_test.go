package mysql_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"thing-connect/internal/admin"
	"thing-connect/internal/objstore"
	r "thing-connect/internal/recognition"
	"thing-connect/internal/recognitionprovider"
	m "thing-connect/internal/store/mysql"
	adminmysql "thing-connect/internal/store/mysql/admin"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
)

type mockS3Server struct {
	srv     *httptest.Server
	mu      sync.Mutex
	objects map[string][]byte
	bucket  string
}

func newMockS3(t *testing.T, bucket string) (*mockS3Server, objstore.Config) {
	t.Helper()
	ms := &mockS3Server{objects: map[string][]byte{}, bucket: bucket}
	ms.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		key := strings.TrimPrefix(req.URL.Path, "/"+bucket+"/")
		ms.mu.Lock()
		defer ms.mu.Unlock()
		switch req.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(req.Body)
			if req.Header.Get("X-Amz-Content-Sha256") == "STREAMING-AWS4-HMAC-SHA256-PAYLOAD" {
				body = decodeMockAWSChunked(body)
			}
			ms.objects[key] = body
			w.Header().Set("ETag", `"mock-etag"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			data, ok := ms.objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", intToStr(len(data)))
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.Header().Set("ETag", `"mock-etag"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := ms.objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if disp := req.URL.Query().Get("response-content-disposition"); disp != "" {
				w.Header().Set("Content-Disposition", disp)
			}
			w.Header().Set("Content-Length", intToStr(len(data)))
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.Header().Set("ETag", `"mock-etag"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(ms.objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(ms.srv.Close)
	cfg := objstore.DefaultConfig()
	cfg.Enabled = true
	cfg.Endpoint = ms.srv.URL
	cfg.Region = "cn-beijing"
	cfg.Bucket = bucket
	cfg.KeyPrefix = "recognition"
	cfg.ForcePathStyle = true
	cfg.AccessKeyID = "test-ak"
	cfg.AccessKeySecret = "test-sk"
	return ms, cfg
}

func (ms *mockS3Server) count() int {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return len(ms.objects)
}

func decodeMockAWSChunked(raw []byte) []byte {
	var out bytes.Buffer
	for len(raw) > 0 {
		idx := bytes.Index(raw, []byte("\r\n"))
		if idx < 0 {
			break
		}
		header := string(raw[:idx])
		if semi := strings.IndexByte(header, ';'); semi >= 0 {
			header = header[:semi]
		}
		n := 0
		for _, ch := range header {
			n *= 16
			switch {
			case ch >= '0' && ch <= '9':
				n += int(ch - '0')
			case ch >= 'a' && ch <= 'f':
				n += int(ch-'a') + 10
			case ch >= 'A' && ch <= 'F':
				n += int(ch-'A') + 10
			}
		}
		raw = raw[idx+2:]
		if n == 0 || len(raw) < n {
			break
		}
		out.Write(raw[:n])
		raw = raw[n:]
		if bytes.HasPrefix(raw, []byte("\r\n")) {
			raw = raw[2:]
		}
	}
	return out.Bytes()
}

func recWAV(seconds int) []byte {
	b := make([]byte, 44+16000*seconds)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], 8000)
	binary.LittleEndian.PutUint32(b[28:], 16000)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(len(b)-44))
	return b
}

func intToStr(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

type fakeUnifiedProvider struct {
	mu           sync.Mutex
	asrPollCount int
	analyzeCalls int
	asrSubmits   int
	summaryCalls int
	summaryErr   error
	exportClient *recognitionprovider.Client
}

func (p *fakeUnifiedProvider) Analyze(_ context.Context, _ r.Config, _ r.Scheme, data []byte) (r.Result, r.CallUsage, error) {
	p.mu.Lock()
	p.analyzeCalls++
	p.mu.Unlock()
	if len(data) < 44 {
		return r.Result{}, r.CallUsage{}, r.ErrInvalid
	}
	in, out := int64(25), int64(12)
	return r.Result{Summary: "检测到异常环境声", Alarm: true, Labels: []string{"哭声"}, Details: map[string]any{}}, r.CallUsage{Input: &in, Output: &out}, nil
}

func (p *fakeUnifiedProvider) Synthesize(_ context.Context, _ r.Config, _ r.Scheme, _ string) ([]byte, r.CallUsage, error) {
	ch := int64(8)
	return recWAV(1), r.CallUsage{Characters: &ch}, nil
}

func (p *fakeUnifiedProvider) MeasureAudio(ctx context.Context, file *os.File, format r.AudioFormatSpec) (int64, error) {
	return p.exportClient.MeasureAudio(ctx, file, format)
}

func (p *fakeUnifiedProvider) SubmitASR(_ context.Context, _ r.Config, _ string, fileURL string, _ bool) (string, error) {
	p.mu.Lock()
	p.asrSubmits++
	p.mu.Unlock()
	// Verify signed OSS URL is actually reachable and returns non-empty audio.
	resp, err := http.Get(fileURL)
	if err != nil {
		return "", r.ErrUnavailable
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || len(b) == 0 {
		return "", r.ErrProviderRejected
	}
	return "ext-asr-task-001", nil
}

func (p *fakeUnifiedProvider) PollASR(_ context.Context, _ r.Config, extID string) (r.ASRPollOutcome, error) {
	p.mu.Lock()
	p.asrPollCount++
	cnt := p.asrPollCount
	p.mu.Unlock()
	if cnt == 1 {
		return r.ASRPollOutcome{TaskID: extID, Status: "processing"}, nil
	}
	spk0, spk1 := 0, 1
	sec := int64(660)
	return r.ASRPollOutcome{
		TaskID: extID,
		Status: "succeeded",
		Segments: []r.TranscriptSegment{
			{Seq: 1, SpeakerID: &spk0, StartMS: 0, EndMS: 5000, Content: "我们决定将录音笔彻底并入统一 AI 识别体系。"},
			{Seq: 2, SpeakerID: &spk1, StartMS: 5200, EndMS: 11000, Content: "同意，同时取消 10 分钟录音时长限制，改为按字节上限控制。"},
		},
		Usage: r.CallUsage{AudioSeconds: &sec},
	}, nil
}

func (p *fakeUnifiedProvider) Summarize(_ context.Context, _ r.Config, _ r.SummaryConfig, _ []byte) (json.RawMessage, r.CallUsage, error) {
	p.mu.Lock()
	p.summaryCalls++
	err := p.summaryErr
	p.mu.Unlock()
	if err != nil {
		return nil, r.CallUsage{}, err
	}
	in, out := int64(180), int64(90)
	return json.RawMessage(`{"eyebrow":"架构评审 · 统一收敛","title":"AI 会议纪要统一收敛至 AI 识别架构","subtitle":"决议将 AI 会议纪要统一收敛至 **AI 识别架构** 并取消 10 分钟限制。","parts":[{"label":"PART 1","title":"共识与下一步","cards":[{"title":"核心措施","blocks":[{"type":"step_flow","steps":[{"num":"1","title":"完成 M1-M3 后端重构","badge":"本周","detail":"服务端按阶段落地统一识别架构与私有 OSS 存储"}]}]}]}]}`), r.CallUsage{Input: &in, Output: &out}, nil
}

func (p *fakeUnifiedProvider) ExportDocument(ctx context.Context, format string, task r.Task, segments []r.TranscriptSegment) (r.ExportDocument, error) {
	return p.exportClient.ExportDocument(ctx, format, task, segments)
}

func generateTestOgg(t *testing.T, seconds int) (*os.File, int64, string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("ffmpeg is required in CI")
		}
		t.Skip("ffmpeg not installed")
	}
	p := filepath.Join(t.TempDir(), "meeting.ogg")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono", "-t", intToStr(seconds), "-c:a", "libopus", "-b:a", "12k", "-f", "ogg", p)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg ogg failed: %v: %s", err, out)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f, int64(len(raw)), hex.EncodeToString(sum[:])
}

func TestUnifiedAIRecognitionEndToEndIntegration(t *testing.T) {
	db := openTestDB(t)
	if err := mysqlmigrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	ownerID := seedUser(t, db)
	guestID := seedUser(t, db)
	devID, _ := seedPool(t, db)
	res, err := db.Exec(`INSERT INTO device_bind(device_id,user_id,bind_time) VALUES(?,?,NOW())`, devID, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	bindDBID, _ := res.LastInsertId()
	defer func() {
		_, _ = db.Exec(`DELETE FROM recognition_transcript_segment WHERE task_id IN (SELECT id FROM recognition_task WHERE device_id=?)`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_media WHERE task_id IN (SELECT id FROM recognition_task WHERE device_id=?)`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_call WHERE task_id IN (SELECT id FROM recognition_task WHERE device_id=?)`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_outbox WHERE device_id=?`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_task WHERE device_id=?`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_device WHERE device_id=?`, devID)
		cleanBind(t, db, devID)
	}()
	// Grant share access to guestID on this device.
	shareTokenDigest := sha256.Sum256([]byte("share-" + devID))
	if _, err := db.Exec(`INSERT INTO device_shares(token_digest,binding_id,binding_revision,device_id,owner_id,expires_at,claimed_by) VALUES(?,?,1,?,?,?,?)`,
		shareTokenDigest[:], bindDBID, devID, ownerID, time.Now().Add(time.Hour).Unix(), guestID); err != nil {
		t.Fatal(err)
	}

	adminStore := adminmysql.NewRecognitionStore(db)
	adminSvc := admin.NewRecognitionService(adminStore)
	storageEnabledFlag := true
	adminSvc.SetStorageChecker(func(context.Context) bool { return storageEnabledFlag })
	meta := admin.BoardRequestMeta{Actor: admin.AccessIdentity{UserID: 1, Roles: []string{"super_admin"}}, Reason: "集成测试发布类型"}

	// 1. Publish one audio_direct scheme (media_days=0 immediate purge) AND one audio_asr_llm meeting scheme.
	directScheme := r.Scheme{
		Name:       "声音检测-统一测试",
		Pipeline:   r.PipelineAudioDirect,
		MediaType:  "audio",
		Model:      "qwen3-omni-flash",
		Prompt:     "检测异常声音",
		OutputMode: "text_audio",
		Voice:      "Cherry",
		Limits:     r.Limits{MaxFileBytes: 5 << 20, MaxAudioSeconds: 15},
		Retention:  &r.RetentionConfig{MediaDays: 0, ResultDays: 0},
	}
	directPub, err := adminSvc.SaveScheme(ctx, directScheme, "save", 0, meta)
	if err != nil || directPub.Version != 1 || !directPub.Enabled {
		t.Fatalf("save direct scheme: %+v err=%v", directPub, err)
	}

	meetingDraft := r.DefaultMeetingScheme()
	meetingDraft.Name = "AI 会议纪要-统一测试"
	meetingPub, err := adminSvc.SaveScheme(ctx, meetingDraft, "save", 0, meta)
	if err != nil || meetingPub.Version != 1 || !meetingPub.Enabled {
		t.Fatalf("save meeting scheme: %+v err=%v", meetingPub, err)
	}
	defer func() {
		_, _ = db.Exec(`DELETE FROM recognition_scheme_version WHERE scheme_id IN (?,?)`, directPub.ID, meetingPub.ID)
		_, _ = db.Exec(`DELETE FROM recognition_scheme WHERE id IN (?,?)`, directPub.ID, meetingPub.ID)
	}()

	// Wire Service with mock private OSS & fake provider.
	mockOSS, ossCfg := newMockS3(t, "rec-private-test")
	recStore := m.NewRecognitionStore(db)
	prov := &fakeUnifiedProvider{exportClient: recognitionprovider.New()}
	// Load any available TTF so PDF export is tested too.
	for _, fp := range []string{os.Getenv("RECOGNITION_FONT_TTF"), "/System/Library/Fonts/Geneva.ttf", "/System/Library/Fonts/SFNS.ttf"} {
		if fp != "" {
			if b, err := os.ReadFile(fp); err == nil && len(b) > 0 {
				prov.exportClient.SetFont(b)
				break
			}
		}
	}
	cfg := r.DefaultConfig()
	cfg.APIKey = "test-main-key"
	svc := r.New(recStore, prov, cfg)
	if err := svc.ConfigureStorage(ossCfg); err != nil {
		t.Fatal(err)
	}

	ownerActor := r.Actor{UserID: ownerID}
	guestActor := r.Actor{UserID: guestID}
	devActor := r.Actor{DeviceID: devID}

	// 2. Shared guest can enable meeting notes. Owner and guest edit the same policy.
	initial, err := svc.SetSelection(ctx, guestActor, devID, true, []r.Binding{{ID: meetingPub.ID, Version: meetingPub.Version}}, 0)
	if err != nil || initial.IsOwner || len(initial.Schemes) != 1 || initial.Schemes[0].OwnerOnly {
		t.Fatalf("guest meeting selection: %+v, %v", initial, err)
	}

	// Owner enables BOTH audio_direct and audio_asr_llm.
	state, err := svc.SetSelection(ctx, ownerActor, devID, true, []r.Binding{
		{ID: directPub.ID, Version: directPub.Version},
		{ID: meetingPub.ID, Version: meetingPub.Version},
	}, initial.Policy.Revision)
	if err != nil {
		t.Fatalf("owner SetSelection failed: %v", err)
	}

	// 3. CRITICAL backward compat: GET /v1/recognition/config top-level upload_limits
	//    and effective_enabled MUST strictly reflect audio_direct ONLY (5 MiB / 15s),
	//    unpolluted by audio_asr_llm (24 MiB / 0s).
	devState, err := svc.State(ctx, devActor, devID)
	if err != nil {
		t.Fatal(err)
	}
	if !devState.EffectiveEnabled || devState.Limits.MaxFileBytes != 5<<20 || devState.Limits.MaxAudioSeconds != 15 {
		t.Fatalf("top-level legacy upload_limits polluted by audio_asr_llm: %+v", devState.Limits)
	}
	if !devState.Pipelines[r.PipelineAudioASRLLM].EffectiveEnabled {
		t.Fatalf("expected audio_asr_llm pipeline enabled: %+v", devState.Pipelines)
	}

	// 4. audio_direct legacy submission with OSS enabled: stores in OSS (no MySQL BLOB),
	//    runs analysis + TTS to OSS, and media_days=0 immediately purges source after terminal!
	directTask, fresh, err := svc.Submit(ctx, devActor, devID, r.Request{
		ID:        "legacy-direct-1",
		Revision:  state.Policy.Revision,
		MediaType: "audio",
		Data:      recWAV(2),
	})
	if err != nil || !fresh || directTask.Status != "queued" {
		t.Fatalf("direct Submit failed: task=%+v fresh=%v err=%v", directTask, fresh, err)
	}
	// Verify recognition_task.media is NULL when OSS is enabled.
	var blobLen int
	if err := db.Get(&blobLen, `SELECT COALESCE(OCTET_LENGTH(media),0) FROM recognition_task WHERE device_id=? AND request_id='legacy-direct-1'`, devID); err != nil || blobLen != 0 {
		t.Fatalf("expected NULL media BLOB with OSS enabled, got len=%d err=%v", blobLen, err)
	}
	// Run MaintainOnce BEFORE completion: media_days=0 MUST NOT purge while task is queued!
	if err := svc.PurgeDueMedia(ctx); err != nil {
		t.Fatal(err)
	}
	if mockOSS.count() != 1 {
		t.Fatalf("media_days=0 prematurely purged active queued audio! objects=%d", mockOSS.count())
	}
	// Claim & execute analysis + tts via fast pool.
	runOneStage := func(pool string) {
		t.Helper()
		w, err := recStore.ClaimStagePool(ctx, pool)
		if err != nil {
			t.Fatalf("ClaimStagePool(%s) failed: %v", pool, err)
		}
		p, _ := r.PipelineFor(w.Pipeline)
		done := p.Execute(ctx, *w, r.StageDeps{Config: cfg, Provider: prov, Long: prov, Storage: svc.StorageClient(), Now: time.Now})
		if err := recStore.Complete(ctx, done); err != nil {
			t.Fatalf("Complete(%s) failed: %v", w.Stage, err)
		}
	}
	for _, wrong := range []string{r.PoolVision, r.PoolAsync} {
		if work, err := recStore.ClaimStagePool(ctx, wrong); work != nil || !errors.Is(err, r.ErrNotFound) {
			t.Fatalf("wrong pool %s claimed fast work: %v", wrong, err)
		}
	}
	runOneStage(r.PoolFast) // analysis
	runOneStage(r.PoolFast) // tts (uploaded to OSS)
	// Device downloads TTS transparently via legacy Audio() path from OSS!
	ttsBytes, err := svc.Audio(ctx, devActor, devID, "legacy-direct-1", "item_1")
	if err != nil || len(ttsBytes) < 44 {
		t.Fatalf("TTS download from OSS failed: len=%d err=%v", len(ttsBytes), err)
	}
	// Now task is succeeded -> PurgeDueMedia deletes source audio (media_days=0) while keeping TTS!
	if err := svc.PurgeDueMedia(ctx); err != nil {
		t.Fatal(err)
	}
	var purgedCount int
	if err := db.Get(&purgedCount, `SELECT COUNT(*) FROM recognition_media m JOIN recognition_task t ON t.id=m.task_id WHERE t.device_id=? AND t.request_id='legacy-direct-1' AND m.role='source' AND m.purged_at IS NOT NULL AND m.object_key=''`, devID); err != nil || purgedCount != 1 {
		t.Fatalf("expected source audio purged after terminal state, purgedCount=%d err=%v", purgedCount, err)
	}

	// 5. Save v2 of meeting scheme directly (save takes effect immediately without a separate publish)
	//    and without re-calling SetSelection on the device: State, Negotiate, and SubmitLongAudio MUST resolve v2!
	meetingV2Draft := meetingPub
	meetingV2Draft.Summary.OutputSchema.Title = "AI 深度纪要"
	meetingV2Pub, err := adminSvc.SaveScheme(ctx, meetingV2Draft, "save", meetingPub.Revision, meta)
	if err != nil || meetingV2Pub.Version != 2 || !meetingV2Pub.Enabled {
		t.Fatalf("save meeting v2 failed: %+v err=%v", meetingV2Pub, err)
	}
	devStateV2, err := svc.State(ctx, devActor, devID)
	if err != nil || len(devStateV2.Pipelines[r.PipelineAudioASRLLM].Schemes) != 1 || devStateV2.Pipelines[r.PipelineAudioASRLLM].Schemes[0].SchemeVersion != 2 {
		t.Fatalf("expected State to resolve latest published scheme v2, got %+v err=%v", devStateV2.Pipelines[r.PipelineAudioASRLLM], err)
	}

	// audio_asr_llm end-to-end with >10 min (660s = 11 min) real Ogg Opus audio!
	negResp, err := svc.Negotiate(ctx, devActor, devID, r.NegotiateRequest{
		Pipelines: []string{r.PipelineAudioASRLLM},
		AudioFormats: []r.AudioFormatSpec{
			{Codec: "opus", Container: "ogg", SampleRateHz: 16000, Channels: 1},
			{Codec: "pcm_s16le", Container: "wav", SampleRateHz: 16000, Channels: 1},
		},
	})
	if err != nil || !negResp.Pipelines[r.PipelineAudioASRLLM].EffectiveEnabled || negResp.Pipelines[r.PipelineAudioASRLLM].Preferred.Container != "ogg" || len(negResp.Pipelines[r.PipelineAudioASRLLM].Schemes) != 1 || negResp.Pipelines[r.PipelineAudioASRLLM].Schemes[0].SchemeVersion != 2 {
		t.Fatalf("Negotiate failed: %+v err=%v", negResp, err)
	}

	oggFile, oggBytes, oggSHA := generateTestOgg(t, 660) // 11 minutes > 10-minute old cap!
	longTask, fresh, err := svc.SubmitLongAudio(ctx, devActor, devID, r.LongUploadRequest{
		ID:          "meeting-11min-1",
		Revision:    state.Policy.Revision,
		SchemeID:    meetingPub.ID,
		MediaType:   "audio",
		AudioFormat: "opus",
		Container:   "ogg",
		SampleRate:  16000,
		Channels:    1,
		File:        oggFile,
		FileBytes:   oggBytes,
		SHA256:      oggSHA,
	})
	if err != nil || !fresh || longTask.Status != "queued" || longTask.DurationMS < 659000 || len(longTask.Results) != 1 || longTask.Results[0].SchemeVersion != 2 || longTask.Results[0].SummaryStage == nil || longTask.Results[0].SummaryStage.OutputSchema == nil || longTask.Results[0].SummaryStage.OutputSchema.Title != "AI 深度纪要" {
		t.Fatalf("SubmitLongAudio(660s) failed: task=%+v fresh=%v err=%v", longTask, fresh, err)
	}
	// Idempotent retry returns same task with fresh=false without double-charging!
	_, _ = oggFile.Seek(0, io.SeekStart)
	replayTask, fresh2, err := svc.SubmitLongAudio(ctx, devActor, devID, r.LongUploadRequest{
		ID: "meeting-11min-1", Revision: state.Policy.Revision, SchemeID: meetingPub.ID,
		MediaType: "audio", AudioFormat: "opus", Container: "ogg", SampleRate: 16000, Channels: 1,
		File: oggFile, FileBytes: oggBytes, SHA256: oggSHA,
	})
	if err != nil || fresh2 || replayTask.PublicID != longTask.PublicID {
		t.Fatalf("idempotent replay failed: task=%+v fresh=%v err=%v", replayTask, fresh2, err)
	}

	// Execute async ASR stages (submit -> poll processing -> poll succeeded) & fast summary stage.
	runOneStage(r.PoolAsync) // asr_submit
	_, _ = db.Exec(`UPDATE recognition_task SET next_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE public_id=?`, longTask.PublicID)
	runOneStage(r.PoolAsync) // asr_poll (processing -> requeued)
	_, _ = db.Exec(`UPDATE recognition_task SET next_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE public_id=?`, longTask.PublicID)
	runOneStage(r.PoolAsync) // asr_poll (succeeded -> segments persisted)
	runOneStage(r.PoolFast)  // summary (LLM structured_result persisted)

	// Verify owner can list records, inspect detail, read segments, sign inline & attachment URLs, export MD/TXT/PDF.
	ownerRecs, err := svc.UserRecords(ctx, ownerActor, r.RecordFilter{DeviceID: devID, Pipeline: r.PipelineAudioASRLLM})
	if err != nil || len(ownerRecs) != 1 || ownerRecs[0].Status != "succeeded" {
		t.Fatalf("owner UserRecords failed: recs=%+v err=%v", ownerRecs, err)
	}
	detail, err := svc.UserRecordDetail(ctx, ownerActor, longTask.PublicID)
	if err != nil || len(detail.Media) != 1 || !detail.Media[0].Available || !detail.Capabilities.DownloadAudioEnabled {
		t.Fatalf("owner UserRecordDetail failed: detail=%+v err=%v", detail, err)
	}
	segs, err := svc.UserRecordSegments(ctx, ownerActor, longTask.PublicID, 0)
	if err != nil || len(segs) != 2 {
		t.Fatalf("owner UserRecordSegments failed: segs=%+v err=%v", segs, err)
	}
	// Presigned attachment download URL works end-to-end against mock OSS!
	dlURL, err := svc.UserRecordMediaURL(ctx, ownerActor, longTask.PublicID, detail.Media[0].MediaID, "attachment")
	if err != nil || dlURL.URL == "" {
		t.Fatalf("UserRecordMediaURL(attachment) failed: %+v err=%v", dlURL, err)
	}
	dlResp, err := http.Get(dlURL.URL)
	if err != nil {
		t.Fatal(err)
	}
	dlBytes, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != 200 || int64(len(dlBytes)) != oggBytes || !strings.Contains(dlResp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("presigned download mismatch: status=%d bytes=%d/%d disp=%q", dlResp.StatusCode, len(dlBytes), oggBytes, dlResp.Header.Get("Content-Disposition"))
	}
	// Export MD, TXT, and PDF.
	for _, fmtName := range []string{"md", "txt"} {
		doc, err := svc.UserRecordExport(ctx, ownerActor, longTask.PublicID, fmtName)
		if err != nil || !strings.Contains(string(doc.Data), "AI 会议纪要") || !strings.Contains(string(doc.Data), "完成 M1-M3 后端重构") {
			t.Fatalf("export(%s) failed: err=%v", fmtName, err)
		}
	}
	if len(prov.exportClient.Font) > 0 {
		pdfDoc, err := svc.UserRecordExport(ctx, ownerActor, longTask.PublicID, "pdf")
		if err != nil || !bytes.HasPrefix(pdfDoc.Data, []byte("%PDF-")) {
			t.Fatalf("export(pdf) failed: err=%v len=%d", err, len(pdfDoc.Data))
		}
	}

	// 6. Missing timestamps fail closed. Claiming at task creation opens all authorized media paths.
	if _, err := svc.UserRecordDetail(ctx, guestActor, longTask.PublicID); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("missing share start allowed detail: %v", err)
	}
	if _, err := db.Exec(`UPDATE device_shares SET claimed_at=(SELECT created_at FROM recognition_task WHERE public_id=?) WHERE token_digest=?`, longTask.PublicID, shareTokenDigest[:]); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.UserRecords(ctx, guestActor, r.RecordFilter{DeviceID: devID, Pipeline: r.PipelineAudioASRLLM}); err != nil || len(got) != 1 || got[0].PublicID != longTask.PublicID {
		t.Fatalf("guest records: %+v %v", got, err)
	}
	if _, err := svc.UserRecordDetail(ctx, guestActor, longTask.PublicID); err != nil {
		t.Fatalf("guest detail: %v", err)
	}
	if got, err := svc.UserRecordSegments(ctx, guestActor, longTask.PublicID, 0); err != nil || len(got) != 2 {
		t.Fatalf("guest transcript: %v", err)
	}
	if _, err := svc.UserRecordMediaURL(ctx, guestActor, longTask.PublicID, detail.Media[0].MediaID, "attachment"); err != nil {
		t.Fatalf("guest download: %v", err)
	}
	if _, err := svc.UserRecordExport(ctx, guestActor, longTask.PublicID, "md"); err != nil {
		t.Fatalf("guest export: %v", err)
	}
	if _, err := svc.Get(ctx, guestActor, devID, longTask.ID); err != nil {
		t.Fatalf("legacy guest request: %v", err)
	}

	if got, err := svc.List(ctx, guestActor, devID, 0); err != nil || len(got) != 2 {
		t.Fatalf("legacy list: %d %v", len(got), err)
	}

	// A later re-claim cannot retrieve earlier meetings, including through the old request path.
	if _, err := db.Exec(`UPDATE device_shares SET claimed_at=claimed_at+INTERVAL 1 MICROSECOND WHERE token_digest=?`, shareTokenDigest[:]); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, guestActor, devID, longTask.ID); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("legacy guest request after re-claim: %v", err)
	}
	if got, err := svc.List(ctx, guestActor, devID, 0); err != nil || len(got) != 1 || got[0].Pipeline != r.PipelineAudioDirect {
		t.Fatalf("legacy list after re-claim: %d %v", len(got), err)
	}
	guestRecs, err := svc.UserRecords(ctx, guestActor, r.RecordFilter{DeviceID: devID})
	if err != nil || len(guestRecs) != 1 || guestRecs[0].Pipeline != r.PipelineAudioDirect {
		t.Fatalf("shared guest leaked owner_only records: recs=%+v err=%v", guestRecs, err)
	}
	if _, err := svc.UserRecordDetail(ctx, guestActor, longTask.PublicID); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("guest accessed owner_only detail: %v", err)
	}
	if _, err := svc.UserRecordSegments(ctx, guestActor, longTask.PublicID, 0); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("guest accessed owner_only segments: %v", err)
	}
	if _, err := svc.UserRecordMediaURL(ctx, guestActor, longTask.PublicID, detail.Media[0].MediaID, "inline"); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("guest accessed owner_only media URL: %v", err)
	}
	if _, err := svc.UserRecordExport(ctx, guestActor, longTask.PublicID, "md"); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("guest accessed owner_only export: %v", err)
	}

	// 7. Admin privacy boundary: Admin sees calls ledger & stage status, NEVER summary text or audio URLs!
	adminPage, err := adminSvc.Records(ctx, admin.RecognitionRecordFilter{DeviceID: devID, Pipeline: r.PipelineAudioASRLLM})
	if err != nil || len(adminPage.Items) != 1 {
		t.Fatalf("admin Records failed: %+v err=%v", adminPage, err)
	}
	adminRec := adminPage.Items[0]
	if !adminRec.OwnerOnly || len(adminRec.Calls) != 2 || adminRec.Task.Results[0].Result != nil || len(adminRec.Task.Results[0].SummaryStage.StructuredResult) != 0 {
		t.Fatalf("admin privacy boundary violated: %+v", adminRec)
	}

	// 8. Storage disabled behavior boundary:
	//    - Negotiate & SubmitLongAudio return ErrStorageDisabled (503/50300)
	//    - Existing transcript & export remain readable, media marked unavailable!
	if err := svc.ConfigureStorage(objstore.DefaultConfig()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Negotiate(ctx, devActor, devID, r.NegotiateRequest{Pipelines: []string{r.PipelineAudioASRLLM}}); !errors.Is(err, r.ErrStorageDisabled) {
		t.Fatalf("expected ErrStorageDisabled on negotiate without OSS, got %v", err)
	}
	detailNoOSS, err := svc.UserRecordDetail(ctx, ownerActor, longTask.PublicID)
	if err != nil || detailNoOSS.Media[0].Available {
		t.Fatalf("expected historical detail readable with media unavailable when OSS disabled: %+v err=%v", detailNoOSS, err)
	}
	if _, err := svc.UserRecordExport(ctx, ownerActor, longTask.PublicID, "md"); err != nil {
		t.Fatalf("historical export must remain available without OSS: %v", err)
	}

	// Re-enable OSS on a DIFFERENT bucket -> verify storage_scope prevents cross-bucket purge!
	otherOSS, otherCfg := newMockS3(t, "rec-private-other-bucket")
	if err := svc.ConfigureStorage(otherCfg); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`UPDATE recognition_media SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 HOUR WHERE task_id=(SELECT id FROM recognition_task WHERE public_id=?)`, longTask.PublicID)
	if err := svc.PurgeDueMedia(ctx); err != nil {
		t.Fatal(err)
	}
	var unpurged int
	if err := db.Get(&unpurged, `SELECT COUNT(*) FROM recognition_media WHERE purged_at IS NULL AND task_id=(SELECT id FROM recognition_task WHERE public_id=?)`, longTask.PublicID); err != nil || unpurged != 1 || otherOSS.count() != 0 {
		t.Fatalf("storage_scope failed to protect cross-bucket deletion! unpurged=%d", unpurged)
	}
	// Restore original OSS -> now expired media purges cleanly!
	_ = svc.ConfigureStorage(ossCfg)
	if err := svc.PurgeDueMedia(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Get(&unpurged, `SELECT COUNT(*) FROM recognition_media WHERE purged_at IS NULL AND task_id=(SELECT id FROM recognition_task WHERE public_id=?)`, longTask.PublicID); err != nil || unpurged != 0 {
		t.Fatalf("expired media did not purge on matching storage_scope: unpurged=%d", unpurged)
	}

	if _, err := db.Exec(`UPDATE device_shares SET claimed_at=(SELECT created_at FROM recognition_task WHERE public_id=?) WHERE token_digest=?`, longTask.PublicID, shareTokenDigest[:]); err != nil {
		t.Fatal(err)
	}
	if info, err := svc.UserRecordDetail(ctx, guestActor, longTask.PublicID); err != nil || len(info.Media) != 1 || info.Media[0].Available {
		t.Fatalf("purged media in guest detail: %v", err)
	}
	if _, err := svc.UserRecordMediaURL(ctx, guestActor, longTask.PublicID, detail.Media[0].MediaID, "attachment"); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("guest downloaded purged media: %v", err)
	}

	// 9. Stale 'uploading' placeholder >90s is discarded and releases quota & request_id!
	_, _ = oggFile.Seek(0, io.SeekStart)
	prep, err := recStore.PrepareLongUpload(ctx, devActor, devID, r.LongUploadRequest{
		ID: "stale-upload-1", Revision: state.Policy.Revision, SchemeID: meetingPub.ID,
		MediaType: "audio", AudioFormat: "opus", Container: "ogg", SampleRate: 16000, Channels: 1,
		FileBytes: oggBytes, SHA256: oggSHA,
	}, 60000, ossCfg.Scope(), ossCfg.KeyPrefix)
	if err != nil || !prep.Fresh {
		t.Fatalf("PrepareLongUpload failed: %+v err=%v", prep, err)
	}
	_, _ = db.Exec(`UPDATE recognition_task SET created_at=UTC_TIMESTAMP(6)-INTERVAL 120 SECOND WHERE id=?`, prep.TaskKey)
	if err := recStore.CleanStaleUploads(ctx); err != nil {
		t.Fatal(err)
	}
	var staleStatus string
	var staleCharged bool
	if err := db.QueryRow(`SELECT status,charged FROM recognition_task WHERE id=?`, prep.TaskKey).Scan(&staleStatus, &staleCharged); err != nil || staleStatus != "discarded" || staleCharged {
		t.Fatalf("stale upload not discarded/refunded: status=%s charged=%v err=%v", staleStatus, staleCharged, err)
	}

	// 10. Lease expiry transitions processing ASR task to 'unknown' and NEVER re-claims it!
	_, _ = oggFile.Seek(0, io.SeekStart)
	t2, _, err := svc.SubmitLongAudio(ctx, devActor, devID, r.LongUploadRequest{
		ID: "lease-expire-1", Revision: state.Policy.Revision, SchemeID: meetingPub.ID,
		MediaType: "audio", AudioFormat: "opus", Container: "ogg", SampleRate: 16000, Channels: 1,
		File: oggFile, FileBytes: oggBytes, SHA256: oggSHA,
	})
	if err != nil {
		t.Fatal(err)
	}
	wExp, err := recStore.ClaimStagePool(ctx, r.PoolAsync)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`UPDATE recognition_task SET lease_until=UTC_TIMESTAMP(6)-INTERVAL 5 SECOND WHERE id=?`, wExp.TaskKey)
	if err := recStore.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := recStore.ClaimStagePool(ctx, r.PoolAsync); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("recovered unknown task was re-claimed! err=%v", err)
	}
	gotExp, err := svc.Get(ctx, devActor, devID, t2.ID)
	if err != nil || gotExp.Status != "unknown" {
		t.Fatalf("expected status=unknown after lease expiry, got %+v err=%v", gotExp, err)
	}
	// Verify unknown task media has 24h grace period (not purged immediately even if expires_at <= now).
	_, _ = db.Exec(`UPDATE recognition_media SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 MINUTE WHERE task_id=?`, wExp.TaskKey)
	if err := svc.PurgeDueMedia(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Get(&unpurged, `SELECT COUNT(*) FROM recognition_media WHERE task_id=? AND purged_at IS NULL`, wExp.TaskKey); err != nil || unpurged != 1 {
		t.Fatalf("unknown task media purged before 24h grace period! unpurged=%d", unpurged)
	}

	// 11. Unbind/rebind immediately isolates historical records from old owner!
	if _, err := db.Exec(`UPDATE device_bind SET binding_revision=binding_revision+1 WHERE device_id=?`, devID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UserRecordDetail(ctx, ownerActor, longTask.PublicID); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("old owner still accessed record after rebind: %v", err)
	}
	afterRebindRecs, err := svc.UserRecords(ctx, ownerActor, r.RecordFilter{DeviceID: devID})
	if err != nil || len(afterRebindRecs) != 0 {
		t.Fatalf("old records leaked after rebind: %+v err=%v", afterRebindRecs, err)
	}

	if rows, err := svc.UserRecords(ctx, guestActor, r.RecordFilter{DeviceID: devID}); err != nil || len(rows) != 0 {
		t.Fatalf("old guest records after rebind: %+v %v", rows, err)
	}
	if _, err := svc.State(ctx, guestActor, devID); !errors.Is(err, r.ErrForbidden) {
		t.Fatalf("old guest config after rebind: %v", err)
	}

	// 12. Verify unified queuehealth task backlog probe runs cleanly.
	backlog, err := m.NewRecognitionTaskBacklog(db).Backlog(ctx)
	if err != nil {
		t.Fatalf("NewRecognitionTaskBacklog failed: %v", err)
	}
	if backlog.Exhausted < 1 {
		t.Fatalf("expected unknown task reflected in backlog.Exhausted, got %+v", backlog)
	}
}

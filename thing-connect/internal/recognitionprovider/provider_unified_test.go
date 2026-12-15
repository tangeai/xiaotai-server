package recognitionprovider

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	r "thing-connect/internal/recognition"
)

func buildOggPage(headerType byte, granule uint64, serial, seq uint32, packets ...[]byte) []byte {
	var segs []byte
	var payload []byte
	for _, pkt := range packets {
		for len(pkt) >= 255 {
			segs = append(segs, 255)
			payload = append(payload, pkt[:255]...)
			pkt = pkt[255:]
		}
		segs = append(segs, byte(len(pkt)))
		payload = append(payload, pkt...)
	}
	page := make([]byte, 27+len(segs)+len(payload))
	copy(page[0:4], "OggS")
	page[4] = 0
	page[5] = headerType
	binary.LittleEndian.PutUint64(page[6:14], granule)
	binary.LittleEndian.PutUint32(page[14:18], serial)
	binary.LittleEndian.PutUint32(page[18:22], seq)
	page[26] = byte(len(segs))
	copy(page[27:27+len(segs)], segs)
	copy(page[27+len(segs):], payload)
	var crc uint32
	for _, octet := range page {
		crc = crc<<8 ^ oggCRC[byte(crc>>24)^octet]
	}
	binary.LittleEndian.PutUint32(page[22:26], crc)
	return page
}

func generateOggOpusBytes(seconds int, overrideFinalGranule *uint64) []byte {
	const (
		serial  = uint32(0x12345678)
		preSkip = uint16(312)
	)
	head := make([]byte, 19)
	copy(head[0:8], "OpusHead")
	head[8] = 1
	head[9] = 1
	binary.LittleEndian.PutUint16(head[10:12], preSkip)
	binary.LittleEndian.PutUint32(head[12:16], 16000)

	tags := make([]byte, 16)
	copy(tags[0:8], "OpusTags")
	// Vendor length = 0, comment list length = 0.

	var buf bytes.Buffer
	buf.Write(buildOggPage(0x02, 0, serial, 0, head))
	buf.Write(buildOggPage(0x00, 0, serial, 1, tags))

	// Opus TOC byte: config=9 (SILK WB 20ms => 960 samples @ 48kHz), mono, code=0 (1 frame).
	opusPkt := []byte{9 << 3, 0x00, 0x00}
	totalPackets := seconds * 50 // 50 packets/sec @ 20ms each
	var granule uint64
	seq := uint32(2)
	for i := 0; i < totalPackets; {
		batch := 50
		if totalPackets-i < batch {
			batch = totalPackets - i
		}
		pkts := make([][]byte, batch)
		for j := 0; j < batch; j++ {
			pkts[j] = opusPkt
		}
		i += batch
		granule += uint64(batch) * 960
		ht := byte(0x00)
		pageGranule := granule
		if i == totalPackets {
			ht = 0x04
			if overrideFinalGranule != nil {
				pageGranule = *overrideFinalGranule
			}
		}
		buf.Write(buildOggPage(ht, pageGranule, serial, seq, pkts...))
		seq++
	}
	return buf.Bytes()
}

func generateOggOpusFile(t *testing.T, seconds int, overrideFinalGranule *uint64) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.ogg")
	if err := os.WriteFile(path, generateOggOpusBytes(seconds, overrideFinalGranule), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func generateWAVFile(t *testing.T, seconds int, sampleRate uint32, channels uint16, extraChunk bool) *os.File {
	t.Helper()
	dataSize := seconds * int(sampleRate) * int(channels) * 2
	var body bytes.Buffer
	body.WriteString("WAVE")
	if extraChunk {
		body.WriteString("JUNK")
		_ = binary.Write(&body, binary.LittleEndian, uint32(3))
		body.Write([]byte{1, 2, 3, 0}) // 3 bytes + 1 pad byte
	}
	body.WriteString("fmt ")
	_ = binary.Write(&body, binary.LittleEndian, uint32(16))
	_ = binary.Write(&body, binary.LittleEndian, uint16(1))
	_ = binary.Write(&body, binary.LittleEndian, channels)
	_ = binary.Write(&body, binary.LittleEndian, sampleRate)
	_ = binary.Write(&body, binary.LittleEndian, sampleRate*uint32(channels)*2)
	_ = binary.Write(&body, binary.LittleEndian, channels*2)
	_ = binary.Write(&body, binary.LittleEndian, uint16(16))
	body.WriteString("data")
	_ = binary.Write(&body, binary.LittleEndian, uint32(dataSize))
	body.Write(make([]byte, dataSize))

	var wav bytes.Buffer
	wav.WriteString("RIFF")
	_ = binary.Write(&wav, binary.LittleEndian, uint32(body.Len()))
	wav.Write(body.Bytes())

	path := filepath.Join(t.TempDir(), "sample.wav")
	if err := os.WriteFile(path, wav.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestMeasureAudioOverTenMinutesAndCorruptCRC(t *testing.T) {
	c := New()
	// 11 minutes (660s) Ogg Opus is well under 8 MiB and must be accepted (10-minute cap removed).
	longFile := generateOggOpusFile(t, 660, nil)
	ms, err := c.MeasureAudio(context.Background(), longFile, r.AudioFormatSpec{Codec: "opus", Container: "ogg", SampleRateHz: 16000, Channels: 1})
	if err != nil {
		t.Fatalf("MeasureAudio(660s ogg) failed: %v", err)
	}
	if ms < 659000 || ms > 661000 {
		t.Fatalf("unexpected duration_ms=%d for 660s audio", ms)
	}

	// Corrupt one byte in an Ogg page and confirm CRC check rejects as ErrDamagedMedia.
	shortFile := generateOggOpusFile(t, 2, nil)
	raw, err := os.ReadFile(shortFile.Name())
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0xff
	badPath := filepath.Join(t.TempDir(), "corrupt.ogg")
	if err := os.WriteFile(badPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	badFile, err := os.Open(badPath)
	if err != nil {
		t.Fatal(err)
	}
	defer badFile.Close()
	if _, err := c.MeasureAudio(context.Background(), badFile, r.AudioFormatSpec{Codec: "opus", Container: "ogg", SampleRateHz: 16000, Channels: 1}); !errors.Is(err, r.ErrDamagedMedia) {
		t.Fatalf("expected ErrDamagedMedia for corrupt Ogg CRC, got %v", err)
	}

	// Tampered granule position (claiming 0.5s for 10s of Opus packets) must be rejected.
	forgedGranule := uint64(24000)
	forgedFile := generateOggOpusFile(t, 10, &forgedGranule)
	if _, err := c.MeasureAudio(context.Background(), forgedFile, r.AudioFormatSpec{Codec: "opus", Container: "ogg", SampleRateHz: 16000, Channels: 1}); !errors.Is(err, r.ErrDamagedMedia) {
		t.Fatalf("expected ErrDamagedMedia for forged granule, got %v", err)
	}

	// WAV with non-audio JUNK chunk measures exact duration; wrong sample rate is rejected.
	wavFile := generateWAVFile(t, 5, 16000, 1, true)
	wavMS, err := c.MeasureAudio(context.Background(), wavFile, r.AudioFormatSpec{Codec: "pcm_s16le", Container: "wav", SampleRateHz: 16000, Channels: 1})
	if err != nil || wavMS != 5000 {
		t.Fatalf("MeasureAudio(5s wav) = %d, err=%v", wavMS, err)
	}
	badRateWAV := generateWAVFile(t, 1, 44100, 1, false)
	if _, err := c.MeasureAudio(context.Background(), badRateWAV, r.AudioFormatSpec{Codec: "pcm_s16le", Container: "wav", SampleRateHz: 16000, Channels: 1}); !errors.Is(err, r.ErrUnsupportedMedia) {
		t.Fatalf("expected ErrUnsupportedMedia for 44100Hz wav, got %v", err)
	}
}

func TestMeasureAudioCrossCheckRealFFmpegSamples(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed; skipping real-encoder cross-check")
	}
	c := New()
	cases := []struct {
		name    string
		ext     string
		spec    r.AudioFormatSpec
		args    []string
		wantMin int64
		wantMax int64
	}{
		{
			name:    "ogg_opus_20ms_sine_2.35s",
			ext:     "ogg",
			spec:    r.AudioFormatSpec{Codec: "opus", Container: "ogg", SampleRateHz: 16000, Channels: 1},
			args:    []string{"-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=16000:duration=2.35", "-ac", "1", "-c:a", "libopus", "-frame_duration", "20", "-b:a", "48k", "-f", "ogg"},
			wantMin: 2300,
			wantMax: 2400,
		},
		{
			name:    "ogg_opus_60ms_high_bitrate_1.5s",
			ext:     "ogg",
			spec:    r.AudioFormatSpec{Codec: "opus", Container: "ogg", SampleRateHz: 16000, Channels: 1},
			args:    []string{"-v", "error", "-f", "lavfi", "-i", "anoisesrc=sample_rate=16000:duration=1.5", "-ac", "1", "-c:a", "libopus", "-frame_duration", "60", "-b:a", "64k", "-f", "ogg"},
			wantMin: 1450,
			wantMax: 1550,
		},
		{
			name:    "wav_pcm_16k_mono_2.35s",
			ext:     "wav",
			spec:    r.AudioFormatSpec{Codec: "pcm_s16le", Container: "wav", SampleRateHz: 16000, Channels: 1},
			args:    []string{"-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=16000:duration=2.35", "-ac", "1", "-c:a", "pcm_s16le", "-f", "wav"},
			wantMin: 2340,
			wantMax: 2360,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name+"."+tc.ext)
			cmd := exec.Command("ffmpeg", append(tc.args, path)...)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("ffmpeg failed: %v: %s", err, out)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			ms, err := c.MeasureAudio(context.Background(), f, tc.spec)
			if err != nil {
				t.Fatalf("MeasureAudio failed on real ffmpeg output: %v", err)
			}
			if ms < tc.wantMin || ms > tc.wantMax {
				t.Fatalf("MeasureAudio = %d ms, want [%d, %d]", ms, tc.wantMin, tc.wantMax)
			}
		})
	}
}

func TestSubmitPollASRAndSummarize(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodPost && req.URL.Path == "/api/v1/services/audio/asr/transcription":
			if req.Header.Get("X-DashScope-Async") != "enable" || req.Header.Get("Authorization") != "Bearer asr-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request_id": "req-submit-1",
				"output":     map[string]any{"task_id": "asr_task_001", "task_status": "PENDING"},
			})
		case req.Method == http.MethodGet && req.URL.Path == "/api/v1/tasks/asr_task_001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"request_id": "req-poll-1",
				"usage":      map[string]any{"seconds": 660},
				"output": map[string]any{
					"task_id":     "asr_task_001",
					"task_status": "SUCCEEDED",
					"results": []map[string]any{{
						"subtask_status":    "SUCCEEDED",
						"transcription_url": srv.URL + "/result/transcript.json",
					}},
				},
			})
		case req.Method == http.MethodGet && req.URL.Path == "/result/transcript.json":
			spk := 0
			_ = json.NewEncoder(w).Encode(map[string]any{
				"transcripts": []map[string]any{{
					"sentences": []map[string]any{{
						"begin_time": 0,
						"end_time":   3500,
						"speaker_id": spk,
						"text":       "今天拍板统一 AI 识别架构方案。",
					}},
				}},
			})
		case req.Method == http.MethodPost && req.URL.Path == "/compatible-mode/v1/chat/completions":
			if req.Header.Get("Authorization") != "Bearer main-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "sum-1",
				"choices": []map[string]any{{
					"finish_reason": "stop",
					"message": map[string]any{
						"content": `{"brief":"拍板统一 AI 识别重构方案。","decisions":["统一使用私有 OSS"],"todos":[{"task":"完成 M1-M3","owner":"后端","due":"本周"}]}`,
					},
				}},
				"usage": map[string]any{"prompt_tokens": 120, "completion_tokens": 60, "total_tokens": 180},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New()
	cfg := r.Config{
		BaseURL:    srv.URL + "/compatible-mode/v1",
		ASRBaseURL: srv.URL,
		APIKey:     "main-key",
		ASRAPIKey:  "asr-key",
		TTSURL:     srv.URL,
		TTSModel:   "qwen3-tts-flash",
	}
	extID, err := c.SubmitASR(context.Background(), cfg, "qwen-audio-3.1-asr-flash-filetrans", "https://bucket.oss-cn-beijing.aliyuncs.com/a.ogg", true)
	if err != nil || extID != "asr_task_001" {
		t.Fatalf("SubmitASR = %q, err=%v", extID, err)
	}
	outcome, err := c.PollASR(context.Background(), cfg, extID)
	if err != nil || outcome.Status != "succeeded" || len(outcome.Segments) != 1 || outcome.Usage.AudioSeconds == nil || *outcome.Usage.AudioSeconds != 660 {
		t.Fatalf("PollASR = %+v, err=%v", outcome, err)
	}
	spec := *r.DefaultMeetingScheme().Summary
	rawSegments, _ := json.Marshal(outcome.Segments)
	summaryRaw, usage, err := c.Summarize(context.Background(), cfg, spec, rawSegments)
	if err != nil {
		t.Fatalf("Summarize failed: %v", err)
	}
	if err := spec.OutputSchema.ValidateResult(summaryRaw); err != nil {
		t.Fatalf("summary failed FormatSpec validation: %v", err)
	}
	if usage.Input == nil || *usage.Input != 120 || usage.Output == nil || *usage.Output != 60 {
		t.Fatalf("unexpected usage: %+v", usage)
	}
}

func TestExportMarkdownPlainTextAndPDF(t *testing.T) {
	c := New()
	schema := r.DefaultMeetingFormat()
	spk := 0
	task := r.Task{
		PublicID:   "0123456789abcdef0123456789abcdef",
		ID:         "req-1",
		DeviceID:   "dev-01",
		Pipeline:   r.PipelineAudioASRLLM,
		DurationMS: 660000,
		CreatedAt:  time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC),
		Results: []r.Item{{
			ID:       "item_1",
			Pipeline: r.PipelineAudioASRLLM,
			SummaryStage: &r.SummaryStage{
				Status:           "succeeded",
				OutputSchema:     &schema,
				StructuredResult: json.RawMessage(`{"brief":"讨论统一 AI 识别方案。","decisions":["废弃独立录音笔表"],"todos":[{"task":"验收后端","owner":"张三","due":"周五"}]}`),
			},
		}},
	}
	segs := []r.TranscriptSegment{{Seq: 1, SpeakerID: &spk, StartMS: 0, EndMS: 5200, Content: "欢迎参加统一 AI 识别架构评审会。"}}

	md, err := c.ExportDocument(context.Background(), "md", task, segs)
	if err != nil || !strings.HasSuffix(md.Filename, ".md") || !strings.Contains(string(md.Data), "# AI 会议纪要") || !strings.Contains(string(md.Data), "验收后端") {
		t.Fatalf("markdown export failed: err=%v doc=%+v", err, md)
	}
	txt, err := c.ExportDocument(context.Background(), "txt", task, segs)
	if err != nil || !strings.HasSuffix(txt.Filename, ".txt") || !strings.Contains(string(txt.Data), "AI 会议纪要") || !strings.Contains(string(txt.Data), "说话人 1") {
		t.Fatalf("txt export failed: err=%v", err)
	}

	// If a system TTF exists, verify PDF export generates a valid PDF header.
	fontCandidates := []string{
		os.Getenv("RECOGNITION_FONT_TTF"),
		"/System/Library/Fonts/Geneva.ttf",
		"/System/Library/Fonts/SFNS.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
	}
	for _, fp := range fontCandidates {
		if fp == "" {
			continue
		}
		if b, err := os.ReadFile(fp); err == nil && len(b) > 0 {
			c.SetFont(b)
			break
		}
	}
	if len(c.Font) > 0 {
		pdf, err := c.ExportDocument(context.Background(), "pdf", task, segs)
		if err != nil || !bytes.HasPrefix(pdf.Data, []byte("%PDF-")) {
			t.Fatalf("pdf export failed: err=%v len=%d", err, len(pdf.Data))
		}
	}
}

func TestExtractTrueTypeFontFromTTCAndExportPDF(t *testing.T) {
	// Synthetic TTC with an unsupported CFF ("OTTO") subfont followed by a valid TrueType subfont.
	var ttc bytes.Buffer
	ttc.WriteString("ttcf")
	_ = binary.Write(&ttc, binary.BigEndian, uint16(1)) // major
	_ = binary.Write(&ttc, binary.BigEndian, uint16(0)) // minor
	_ = binary.Write(&ttc, binary.BigEndian, uint32(2)) // numFonts
	// Header(12) + 2 offsets(8) = 20.
	// Subfont 0 (OTTO) at offset 20 (12 bytes).
	// Subfont 1 (TTF) at offset 32 (12 header + 16 table dir = 28 bytes; table payload at 60).
	_ = binary.Write(&ttc, binary.BigEndian, uint32(20))
	_ = binary.Write(&ttc, binary.BigEndian, uint32(32))
	// Subfont 0: OTTO header.
	ttc.WriteString("OTTO")
	ttc.Write(make([]byte, 8))
	// Subfont 1: TrueType header with 1 table ("head", 4 bytes at offset 60).
	ttc.Write([]byte{0x00, 0x01, 0x00, 0x00})
	_ = binary.Write(&ttc, binary.BigEndian, uint16(1))
	ttc.Write(make([]byte, 6))
	ttc.WriteString("head")
	_ = binary.Write(&ttc, binary.BigEndian, uint32(0x11223344))
	_ = binary.Write(&ttc, binary.BigEndian, uint32(60))
	_ = binary.Write(&ttc, binary.BigEndian, uint32(4))
	ttc.Write([]byte{0xde, 0xad, 0xbe, 0xef})

	ttf, err := extractTrueTypeFont(ttc.Bytes())
	if err != nil {
		t.Fatalf("extractTrueTypeFont(synthetic TTC) failed: %v", err)
	}
	if !isTrueTypeSFNT(ttf[:4]) || binary.BigEndian.Uint32(ttf[20:24]) != 28 || !bytes.Equal(ttf[28:32], []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Fatalf("unexpected extracted TTF layout: len=%d", len(ttf))
	}

	// Real system TTC test when wqy-zenhei.ttc is present.
	if rawTTC, err := os.ReadFile("/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc"); err == nil && len(rawTTC) > 0 {
		c := New()
		c.SetFont(rawTTC)
		schema := r.DefaultMeetingFormat()
		spk := 0
		task := r.Task{
			PublicID:   "fedcba9876543210fedcba9876543210",
			ID:         "req-ttc",
			DeviceID:   "dev-01",
			Pipeline:   r.PipelineAudioASRLLM,
			DurationMS: 70000,
			CreatedAt:  time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
			Results: []r.Item{{
				ID:       "item_1",
				Pipeline: r.PipelineAudioASRLLM,
				SummaryStage: &r.SummaryStage{
					Status:           "succeeded",
					OutputSchema:     &schema,
					StructuredResult: json.RawMessage(`{"brief":"测试文泉驿 TTC 字体导出中文 PDF。","decisions":["支持 TTC 自动解包"],"todos":[{"task":"验证中文渲染","owner":"后端","due":"今日"}]}`),
				},
			}},
		}
		segs := []r.TranscriptSegment{{Seq: 1, SpeakerID: &spk, StartMS: 0, EndMS: 3000, Content: "这是一段包含中文的逐字稿内容。"}}
		pdf, err := c.ExportDocument(context.Background(), "pdf", task, segs)
		if err != nil || !bytes.HasPrefix(pdf.Data, []byte("%PDF-")) || len(pdf.Data) < 1000 {
			t.Fatalf("PDF export with wqy-zenhei.ttc failed: err=%v len=%d", err, len(pdf.Data))
		}

		// Verify full visual rich brief PDF (tags, timeline, flow, measure cards, callout).
		richSchema := r.DefaultRichBriefFormat()
		task.Results[0].SummaryStage = &r.SummaryStage{
			Status:       "succeeded",
			OutputSchema: &richSchema,
			StructuredResult: json.RawMessage(`{
				"headline": "面霜X因子误换，公司启动召回与致歉方案",
				"summary": "市场调查发现部分顾客使用面霜后**皮肤老化**，内部调查确认系生产环节将**X因子误换成Y因子**所致。",
				"meta": [{"label":"会议","value":"总经理办公室会议"},{"label":"提案方","value":"公关部"}],
				"timeline": [
					{"stage":"起因","title":"生产环节疏忽","badge":"问题根源","detail":"X因子在生产过程中被误换成Y因子。"},
					{"stage":"发现","title":"市场调查发现反馈","badge":"","detail":"市场营销部人员调查发现上述问题。"},
					{"stage":"应对","title":"总经理办公室会议","badge":"进行中","detail":"公关部提出召回、公开声明与品质承诺三项方案。"}
				],
				"flow": [
					{"node":"实际使用 Y因子","sub":"生产疏忽·误换","arrow":"生产环节"},
					{"node":"问题面霜流入市场","sub":"部分顾客使用","arrow":"导致"},
					{"node":"皮肤老化","sub":"已出现于部分顾客","arrow":""}
				],
				"measures": [
					{"title":"全面召回该面霜","detail":"出发点是**不辜负广大顾客的信任**，收回全部问题产品。","owner":"公关部"},
					{"title":"官方微博发布致歉声明","detail":"及时承认生产过程中的错误。","owner":""}
				],
				"insight": "三项措施构成「止损 → 公开认错 → 长期承诺」的主动担责路径。"
			}`),
		}
		richPDF, err := c.ExportDocument(context.Background(), "pdf", task, segs)
		if err != nil || !bytes.HasPrefix(richPDF.Data, []byte("%PDF-")) || len(richPDF.Data) < 1500 {
			t.Fatalf("Rich brief PDF export failed: err=%v len=%d", err, len(richPDF.Data))
		}
	}
}

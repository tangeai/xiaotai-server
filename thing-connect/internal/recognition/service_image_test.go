package recognition

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"thing-connect/internal/objstore"
)

type fakeImageUnifiedStore struct {
	Store
	mu            sync.Mutex
	state         State
	negotiateReq  NegotiateRequest
	negotiateRT   NegotiateRuntime
	negotiateResp NegotiateResponse
	prepCalled    int
	prepReq       ImageBatchPrepare
	prepPrefix    string
	prepScope     string
	prepResp      PrepareImageBatchResult
	prepErr       error
	finalizeCalls []bool
	finalizeErr   error
	finalizeTask  Task
	mediaRow      MediaRecord
	mediaTask     Task
	mediaCaps     SchemeCapabilities
	mediaErr      error
}

func (f *fakeImageUnifiedStore) State(context.Context, Actor, string) (State, error) {
	cp := f.state
	if f.state.Pipelines != nil {
		cp.Pipelines = make(map[string]PipelineState, len(f.state.Pipelines))
		for k, v := range f.state.Pipelines {
			cp.Pipelines[k] = v
		}
	}
	return cp, nil
}
func (f *fakeImageUnifiedStore) Types(context.Context) ([]Scheme, error) { return nil, nil }
func (f *fakeImageUnifiedStore) SetSelection(context.Context, Actor, string, bool, []Binding, int64) (State, error) {
	return State{}, nil
}
func (f *fakeImageUnifiedStore) Submit(context.Context, Actor, string, Request, string) (Task, bool, error) {
	return Task{}, false, nil
}
func (f *fakeImageUnifiedStore) Get(context.Context, Actor, string, string) (Task, error) {
	return Task{}, nil
}
func (f *fakeImageUnifiedStore) List(context.Context, Actor, string, int64) ([]Task, error) {
	return nil, nil
}
func (f *fakeImageUnifiedStore) Audio(context.Context, Actor, string, string, string) ([]byte, error) {
	return nil, nil
}
func (f *fakeImageUnifiedStore) Claim(context.Context) (*Work, error)       { return nil, ErrNotFound }
func (f *fakeImageUnifiedStore) Complete(context.Context, Completion) error { return nil }
func (f *fakeImageUnifiedStore) Recover(context.Context) error              { return nil }
func (f *fakeImageUnifiedStore) ClaimEvents(context.Context, int, time.Duration) ([]Event, error) {
	return nil, nil
}
func (f *fakeImageUnifiedStore) Deliver(context.Context, Event, bool) (bool, error) {
	return false, nil
}
func (f *fakeImageUnifiedStore) AudioMedia(context.Context, Actor, string, string, string) (*MediaRecord, []byte, error) {
	return nil, nil, nil
}
func (f *fakeImageUnifiedStore) DeviceSegments(context.Context, Actor, string, string, int) ([]TranscriptSegment, error) {
	return nil, nil
}
func (f *fakeImageUnifiedStore) Negotiate(_ context.Context, _ Actor, _ string, req NegotiateRequest, rt NegotiateRuntime) (NegotiateResponse, error) {
	f.negotiateReq = req
	f.negotiateRT = rt
	return f.negotiateResp, nil
}
func (f *fakeImageUnifiedStore) PrepareImageBatchUpload(_ context.Context, _ Actor, deviceID string, req ImageBatchPrepare, storageScope string, keyPrefix string) (PrepareImageBatchResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prepCalled++
	f.prepReq = req
	f.prepScope = storageScope
	f.prepPrefix = keyPrefix
	if f.prepErr != nil {
		return PrepareImageBatchResult{}, f.prepErr
	}
	if len(f.prepResp.Media) == 0 && f.prepResp.Fresh {
		media := make([]MediaRecord, 0, len(req.Uploads))
		prefix := strings.Trim(strings.TrimSpace(keyPrefix), "/")
		for _, u := range req.Uploads {
			key := path.Join(prefix, PipelineImageBatchLLM, "20261219", deviceID, "pub01", "source", fmt.Sprintf("%02d.%s", u.Seq, ImageExt(u.Container)))
			media = append(media, MediaRecord{
				ID:           int64(u.Seq),
				TaskID:       f.prepResp.TaskKey,
				Role:         MediaRoleSource,
				Seq:          u.Seq,
				MediaType:    "image",
				Container:    u.Container,
				MimeType:     u.MimeType,
				StorageScope: storageScope,
				ObjectKey:    key,
				FileBytes:    u.Bytes,
				SHA256:       u.SHA256,
				Width:        u.Width,
				Height:       u.Height,
			})
		}
		resp := f.prepResp
		resp.Media = media
		return resp, nil
	}
	return f.prepResp, nil
}
func (f *fakeImageUnifiedStore) SubmitDirectWithMedia(context.Context, Actor, string, Request, string, *MediaRecord) (Task, bool, error) {
	return Task{}, false, nil
}
func (f *fakeImageUnifiedStore) PrepareLongUpload(context.Context, Actor, string, LongUploadRequest, int64, string, string) (PrepareLongUploadResult, error) {
	return PrepareLongUploadResult{}, nil
}
func (f *fakeImageUnifiedStore) FinalizeLongUpload(_ context.Context, _ int64, success bool) (Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finalizeCalls = append(f.finalizeCalls, success)
	if success && f.finalizeErr != nil {
		return Task{}, f.finalizeErr
	}
	return f.finalizeTask, nil
}
func (f *fakeImageUnifiedStore) ClaimStagePool(context.Context, string) (*Work, error) {
	return nil, ErrNotFound
}
func (f *fakeImageUnifiedStore) UserRecords(context.Context, int64, RecordFilter) ([]Task, error) {
	return nil, nil
}
func (f *fakeImageUnifiedStore) UserRecordDetail(context.Context, int64, string) (RecordDetail, error) {
	return RecordDetail{}, nil
}
func (f *fakeImageUnifiedStore) UserRecordSegments(context.Context, int64, string, int) ([]TranscriptSegment, error) {
	return nil, nil
}
func (f *fakeImageUnifiedStore) UserRecordMedia(context.Context, int64, string, int64, string) (MediaRecord, Task, SchemeCapabilities, error) {
	if f.mediaErr != nil {
		return MediaRecord{}, Task{}, SchemeCapabilities{}, f.mediaErr
	}
	return f.mediaRow, f.mediaTask, f.mediaCaps, nil
}
func (f *fakeImageUnifiedStore) UserRecordExport(context.Context, int64, string, string) (Task, []TranscriptSegment, SchemeCapabilities, error) {
	return Task{}, nil, SchemeCapabilities{}, nil
}
func (f *fakeImageUnifiedStore) CleanStaleUploads(context.Context) error   { return nil }
func (f *fakeImageUnifiedStore) CleanExpiredResults(context.Context) error { return nil }
func (f *fakeImageUnifiedStore) DueMediaPurge(context.Context, string, int) ([]MediaRecord, error) {
	return nil, nil
}
func (f *fakeImageUnifiedStore) MarkMediaPurged(context.Context, int64, string) error { return nil }

type stubVisionOnlyProvider struct{}

func (stubVisionOnlyProvider) Analyze(context.Context, Config, Scheme, []byte) (Result, CallUsage, error) {
	return Result{}, CallUsage{}, nil
}
func (stubVisionOnlyProvider) Synthesize(context.Context, Config, Scheme, string) ([]byte, CallUsage, error) {
	return nil, CallUsage{}, nil
}
func (stubVisionOnlyProvider) AnalyzeImages(context.Context, Config, VisionRequest) (json.RawMessage, CallUsage, error) {
	return nil, CallUsage{}, nil
}
func (stubVisionOnlyProvider) RepairVisionOutput(context.Context, Config, VisionRequest, []byte, string) (json.RawMessage, CallUsage, error) {
	return nil, CallUsage{}, nil
}

func makeRawTempImage(t *testing.T, container string) RawImage {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	img.Set(0, 0, color.RGBA{R: 220, G: 80, B: 40, A: 255})
	var buf bytes.Buffer
	switch container {
	case ContainerJPEG:
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
			t.Fatal(err)
		}
	case ContainerPNG:
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unsupported test container %s", container)
	}
	return makeRawTempBytes(t, buf.Bytes())
}

func makeRawTempBytes(t *testing.T, b []byte) RawImage {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "raw-img-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	sum := sha256.Sum256(b)
	return RawImage{File: f, Bytes: int64(len(b)), SHA256: hex.EncodeToString(sum[:])}
}

func newTestObjectStoreServer(t *testing.T, failPutOn func(key string) bool) (*objstore.Client, func() map[string][]byte, func() []string) {
	t.Helper()
	var mu sync.Mutex
	objects := map[string][]byte{}
	deleted := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		key := strings.TrimPrefix(req.URL.Path, "/rec-bucket/")
		mu.Lock()
		defer mu.Unlock()
		switch req.Method {
		case http.MethodPut:
			if failPutOn != nil && failPutOn(key) {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			body, _ := io.ReadAll(req.Body)
			objects[key] = body
			w.Header().Set("ETag", `"etag-1"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			delete(objects, key)
			deleted = append(deleted, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(srv.Close)
	cfg := objstore.DefaultConfig()
	cfg.Enabled = true
	cfg.Endpoint = srv.URL
	cfg.Region = "us-east-1"
	cfg.Bucket = "rec-bucket"
	cfg.KeyPrefix = "rec"
	cfg.ForcePathStyle = true
	cfg.AccessKeyID = "test-ak"
	cfg.AccessKeySecret = "test-sk"
	client, err := objstore.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return client, func() map[string][]byte {
			mu.Lock()
			defer mu.Unlock()
			cp := make(map[string][]byte, len(objects))
			for k, v := range objects {
				cp[k] = v
			}
			return cp
		}, func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), deleted...)
		}
}

func TestSubmitImageBatchUploadsToOSSAndFinalizes(t *testing.T) {
	store := &fakeImageUnifiedStore{
		prepResp:     PrepareImageBatchResult{TaskKey: 10, Fresh: true},
		finalizeTask: Task{PublicID: "pub01", ID: "req-1", Pipeline: PipelineImageBatchLLM, MediaCount: 2, Status: "queued"},
	}
	cfg := DefaultConfig()
	cfg.APIKey = "main-key"
	svc := New(store, stubVisionOnlyProvider{}, cfg)
	client, getObjs, _ := newTestObjectStoreServer(t, nil)
	svc.storage.Store(client)

	task, fresh, err := svc.SubmitImageBatch(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1", ImageBatchRequest{
		ID:       "req-1",
		Revision: 2,
		SchemeID: ImageSchemeGeneralID,
		Question: "桌上有什么？",
		Trigger:  TriggerVoice,
		Files:    []RawImage{makeRawTempImage(t, ContainerJPEG), makeRawTempImage(t, ContainerPNG)},
	})
	if err != nil || !fresh || task.Status != "queued" {
		t.Fatalf("task=%+v fresh=%v err=%v", task, fresh, err)
	}
	if store.prepCalled != 1 || len(store.prepReq.Uploads) != 2 || store.prepReq.Question != "桌上有什么？" || store.prepReq.Trigger != TriggerVoice {
		t.Fatalf("prep=%+v", store.prepReq)
	}
	objs := getObjs()
	if len(objs) != 2 {
		t.Fatalf("expected 2 OSS objects, got %d (%v)", len(objs), objs)
	}
	for _, suffix := range []string{"/source/01.jpg", "/source/02.png"} {
		found := false
		for k := range objs {
			if strings.HasSuffix(k, suffix) {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing object suffix %s in %v", suffix, objs)
		}
	}
	if len(store.finalizeCalls) != 1 || !store.finalizeCalls[0] {
		t.Fatalf("finalizeCalls=%v", store.finalizeCalls)
	}
}

func TestSubmitImageBatchRollsBackAndCleansOrphansOnPartialOSSFailure(t *testing.T) {
	store := &fakeImageUnifiedStore{
		prepResp: PrepareImageBatchResult{TaskKey: 11, Fresh: true},
	}
	cfg := DefaultConfig()
	cfg.APIKey = "main-key"
	svc := New(store, stubVisionOnlyProvider{}, cfg)
	client, getObjs, getDeleted := newTestObjectStoreServer(t, func(key string) bool {
		return strings.HasSuffix(key, "/source/02.png")
	})
	svc.storage.Store(client)

	_, _, err := svc.SubmitImageBatch(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1", ImageBatchRequest{
		ID:       "req-fail",
		Revision: 2,
		Files:    []RawImage{makeRawTempImage(t, ContainerJPEG), makeRawTempImage(t, ContainerPNG)},
	})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
	if len(getObjs()) != 0 {
		t.Fatalf("partial upload must delete uploaded objects, remaining: %v", getObjs())
	}
	if len(getDeleted()) < 2 {
		t.Fatalf("expected delete attempts for batch objects, got %v", getDeleted())
	}
	if len(store.finalizeCalls) != 1 || store.finalizeCalls[0] {
		t.Fatalf("expected FinalizeLongUpload(false), got %v", store.finalizeCalls)
	}
}

func TestSubmitImageBatchRejectsBadImageBeforeReservationAndSupportsReplay(t *testing.T) {
	store := &fakeImageUnifiedStore{
		prepResp: PrepareImageBatchResult{
			TaskKey: 12,
			Fresh:   false,
			Task:    Task{PublicID: "pub-replay", ID: "req-replay", Pipeline: PipelineImageBatchLLM, Status: "queued"},
		},
	}
	cfg := DefaultConfig()
	cfg.APIKey = "main-key"
	svc := New(store, stubVisionOnlyProvider{}, cfg)
	client, getObjs, _ := newTestObjectStoreServer(t, nil)
	svc.storage.Store(client)

	// Corrupt/non-image file rejected before store reservation (never costs quota).
	_, _, err := svc.SubmitImageBatch(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1", ImageBatchRequest{
		ID:       "req-bad",
		Revision: 1,
		Files:    []RawImage{makeRawTempBytes(t, []byte("<svg></svg>"))},
	})
	if !errors.Is(err, ErrUnsupportedMedia) {
		t.Fatalf("expected ErrUnsupportedMedia, got %v", err)
	}
	if store.prepCalled != 0 {
		t.Fatalf("bad image must never reach PrepareImageBatchUpload, called %d times", store.prepCalled)
	}

	// Idempotent replay returns existing task without uploading OSS or finalizing.
	task, fresh, err := svc.SubmitImageBatch(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1", ImageBatchRequest{
		ID:       "req-replay",
		Revision: 1,
		Files:    []RawImage{makeRawTempImage(t, ContainerJPEG)},
	})
	if err != nil || fresh || task.PublicID != "pub-replay" {
		t.Fatalf("replay: task=%+v fresh=%v err=%v", task, fresh, err)
	}
	if len(getObjs()) != 0 || len(store.finalizeCalls) != 0 {
		t.Fatalf("replay must not upload or finalize: objs=%d finalize=%v", len(getObjs()), store.finalizeCalls)
	}

	// Disabled storage rejects immediately before reservation.
	disabled, _ := objstore.New(objstore.DefaultConfig())
	svc.storage.Store(disabled)
	_, _, err = svc.SubmitImageBatch(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1", ImageBatchRequest{
		ID:       "req-nostore",
		Revision: 1,
		Files:    []RawImage{makeRawTempImage(t, ContainerJPEG)},
	})
	if !errors.Is(err, ErrStorageDisabled) {
		t.Fatalf("expected ErrStorageDisabled, got %v", err)
	}
}

func TestImageRuntimeAvailabilityAndUserRecordMediaURL(t *testing.T) {
	store := &fakeImageUnifiedStore{
		state: State{
			Pipelines: map[string]PipelineState{
				PipelineImageBatchLLM: {EffectiveEnabled: true},
			},
		},
	}
	cfg := DefaultConfig()
	cfg.VisionAPIKey = "vision-only-key"
	svc := New(store, stubVisionOnlyProvider{}, cfg)

	// Without storage, image pipeline is effectively disabled in State and rejected in Negotiate.
	st, err := svc.State(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1")
	if err != nil || st.Pipelines[PipelineImageBatchLLM].EffectiveEnabled {
		t.Fatalf("without storage image pipeline must be disabled: %+v %v", st.Pipelines, err)
	}
	if _, err := svc.Negotiate(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1", NegotiateRequest{Pipelines: []string{PipelineImageBatchLLM}}); !errors.Is(err, ErrStorageDisabled) {
		t.Fatalf("negotiate without storage must fail with ErrStorageDisabled, got %v", err)
	}

	// With storage + VisionAPIKey, State and Negotiate enable image_batch_llm even if main APIKey is empty.
	client, _, _ := newTestObjectStoreServer(t, nil)
	svc.storage.Store(client)
	st, err = svc.State(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1")
	if err != nil || !st.Pipelines[PipelineImageBatchLLM].EffectiveEnabled {
		t.Fatalf("with storage and vision key image pipeline should be enabled: %+v %v", st.Pipelines, err)
	}
	if _, err := svc.Negotiate(context.Background(), Actor{DeviceID: "dev-1"}, "dev-1", NegotiateRequest{Pipelines: []string{PipelineImageBatchLLM}}); err != nil {
		t.Fatalf("negotiate: %v", err)
	}
	if !store.negotiateRT.StorageEnabled || !store.negotiateRT.VisionReady || store.negotiateRT.APIReady {
		t.Fatalf("runtime flags: %+v", store.negotiateRT)
	}

	// UserRecordMediaURL enforces ViewMediaEnabled / DownloadMediaEnabled and sequential filenames.
	future := time.Now().UTC().Add(time.Hour)
	store.mediaRow = MediaRecord{
		ID:           7,
		Seq:          3,
		Role:         MediaRoleSource,
		MediaType:    "image",
		Container:    ContainerPNG,
		MimeType:     "image/png",
		StorageScope: client.Scope(),
		ObjectKey:    "rec/image_batch_llm/20261219/dev-1/pub01/source/03.png",
		ExpiresAt:    &future,
	}
	store.mediaTask = Task{
		PublicID:  "0123456789abcdef0123456789abcdef",
		Pipeline:  PipelineImageBatchLLM,
		CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
	}
	store.mediaCaps = SchemeCapabilities{ViewMediaEnabled: true, DownloadMediaEnabled: false}
	res, err := svc.UserRecordMediaURL(context.Background(), Actor{UserID: 1}, store.mediaTask.PublicID, 7, "inline")
	if err != nil || !strings.HasSuffix(res.Filename, "-03.png") || res.MimeType != "image/png" {
		t.Fatalf("inline image url: %+v %v", res, err)
	}
	if _, err := svc.UserRecordMediaURL(context.Background(), Actor{UserID: 1}, store.mediaTask.PublicID, 7, "attachment"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("download disabled must return ErrForbidden, got %v", err)
	}
}

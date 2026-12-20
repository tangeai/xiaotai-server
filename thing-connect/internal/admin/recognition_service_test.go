package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/objstore"
	r "thing-connect/internal/recognition"
	"thing-connect/internal/testenv"
)

type stubRecAdminStore struct {
	state           r.State
	lastMutation    RecognitionMutation
	lastScheme      RecognitionSchemeMutation
	lastFilter      RecognitionRecordFilter
	lastReprocess   RecognitionReprocessMutation
	schemes         []r.Scheme
	recordPage      RecognitionRecordPage
	reprocessRecord RecognitionAdminRecord
	mediaRow        r.MediaRecord
	mediaOwnerOnly  bool
	mediaErr        error
	saveSchemeErr   error
	reprocessErr    error
}

func (s *stubRecAdminStore) State(context.Context, string) (r.State, error) { return s.state, nil }
func (s *stubRecAdminStore) Update(_ context.Context, m RecognitionMutation) (r.State, error) {
	s.lastMutation = m
	return s.state, nil
}
func (s *stubRecAdminStore) Schemes(context.Context) ([]r.Scheme, error) { return s.schemes, nil }
func (s *stubRecAdminStore) SaveScheme(_ context.Context, m RecognitionSchemeMutation) (r.Scheme, error) {
	s.lastScheme = m
	if s.saveSchemeErr != nil {
		return m.Scheme, s.saveSchemeErr
	}
	return m.Scheme, nil
}
func (s *stubRecAdminStore) Records(_ context.Context, f RecognitionRecordFilter) (RecognitionRecordPage, error) {
	s.lastFilter = f
	return s.recordPage, nil
}
func (s *stubRecAdminStore) RecordMedia(_ context.Context, _, _ int64) (r.MediaRecord, bool, error) {
	if s.mediaErr != nil {
		return r.MediaRecord{}, false, s.mediaErr
	}
	return s.mediaRow, s.mediaOwnerOnly, nil
}
func (s *stubRecAdminStore) ReprocessRecord(_ context.Context, m RecognitionReprocessMutation) (RecognitionAdminRecord, error) {
	s.lastReprocess = m
	if s.reprocessErr != nil {
		return RecognitionAdminRecord{}, s.reprocessErr
	}
	return s.reprocessRecord, nil
}

func TestRecognitionServiceMultiPipelineAndStorageGate(t *testing.T) {
	store := &stubRecAdminStore{}
	svc := NewRecognitionService(store)
	storageEnabled := false
	svc.SetStorageChecker(func(context.Context) bool { return storageEnabled })
	meta := BoardRequestMeta{Actor: AccessIdentity{UserID: 1, Roles: []string{"super_admin"}}, Reason: "配置识别类型"}

	// audio_direct with media_days > 0 must be rejected when OSS is disabled.
	direct := r.Scheme{
		Name:       "哭声检测",
		Pipeline:   r.PipelineAudioDirect,
		MediaType:  "audio",
		Model:      "qwen3-omni-flash",
		Prompt:     "检测婴儿哭声",
		OutputMode: "text",
		Limits:     r.Limits{MaxFileBytes: 5 << 20, MaxAudioSeconds: 15},
		Retention:  &r.RetentionConfig{MediaDays: 7, ResultDays: 30},
	}
	if _, err := svc.SaveScheme(context.Background(), direct, "save", 0, meta); !errors.Is(err, ErrRecognitionStorageRequired) {
		t.Fatalf("expected ErrRecognitionStorageRequired, got %v", err)
	}

	// Enabling OSS allows saving audio_direct with media_days > 0.
	storageEnabled = true
	if _, err := svc.SaveScheme(context.Background(), direct, "save", 0, meta); err != nil {
		t.Fatalf("expected save to succeed with OSS enabled, got %v", err)
	}

	// audio_asr_llm meeting notes scheme validates cleanly with unlimited duration (max_audio_seconds=0).
	meeting := r.DefaultMeetingScheme()
	if _, err := svc.SaveScheme(context.Background(), meeting, "save", 0, meta); err != nil {
		t.Fatalf("default meeting scheme rejected: %v", err)
	}
	// Rejects non-zero max_audio_seconds (10-minute cap permanently removed).
	badMeeting := r.DefaultMeetingScheme()
	badMeeting.Limits.MaxAudioSeconds = 600
	if _, err := svc.SaveScheme(context.Background(), badMeeting, "save", 0, meta); !errors.Is(err, r.ErrInvalid) {
		t.Fatalf("expected ErrInvalid for non-zero max_audio_seconds on audio_asr_llm, got %v", err)
	}

	// Update device quota with monthly_audio_seconds.
	sec := int64(72000)
	images := int64(450)
	if _, err := svc.Update(context.Background(), "dev-1", true, 200, &sec, &images, 1, meta); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if store.lastMutation.Limit != 200 || store.lastMutation.MonthlyAudioSeconds == nil || *store.lastMutation.MonthlyAudioSeconds != 72000 ||
		store.lastMutation.MonthlyImageLimit == nil || *store.lastMutation.MonthlyImageLimit != 450 {
		t.Fatalf("unexpected mutation: %+v", store.lastMutation)
	}
	for _, bad := range []int64{-1, 10000001} {
		bad := bad
		if _, err := svc.Update(context.Background(), "dev-1", true, 200, &sec, &bad, 1, meta); !errors.Is(err, r.ErrInvalid) {
			t.Fatalf("monthly_image_limit %d must be rejected, got %v", bad, err)
		}
	}
	// Omitting the image limit leaves the stored value untouched.
	if _, err := svc.Update(context.Background(), "dev-1", true, 200, nil, nil, 1, meta); err != nil || store.lastMutation.MonthlyImageLimit != nil {
		t.Fatalf("optional image limit: %v %+v", err, store.lastMutation)
	}

	// AI 识图 schemes go through the same validation as every pipeline.
	for _, tpl := range r.DefaultImageSchemes() {
		tpl.ID = ""
		if _, err := svc.SaveScheme(context.Background(), tpl, "save", 0, meta); err != nil {
			t.Fatalf("preset %s rejected: %v", tpl.Name, err)
		}
	}
	badImage := r.DefaultImageScheme()
	badImage.ID = ""
	badImage.Limits.MaxBatchFiles = 17
	if _, err := svc.SaveScheme(context.Background(), badImage, "save", 0, meta); !errors.Is(err, r.ErrInvalid) {
		t.Fatalf("batch files above the hard cap must be rejected, got %v", err)
	}
}

func TestAdminRecognitionRecordsFilterParsing(t *testing.T) {
	store := &stubRecAdminStore{
		recordPage: RecognitionRecordPage{
			Items: []RecognitionAdminRecord{{ID: 42, PublicID: "abc", Pipeline: r.PipelineAudioASRLLM, OwnerOnly: true}},
		},
	}
	srv := &HTTPServer{recognition: NewRecognitionService(store)}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/v1/admin/recognition/requests", srv.recognitionRecords)

	req := httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests?device_id=dev-1&user_id=9&pipeline=audio_asr_llm&scheme_id=s1&status=succeeded&cursor=100", nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if store.lastFilter.DeviceID != "dev-1" || store.lastFilter.UserID != 9 || store.lastFilter.Pipeline != "audio_asr_llm" || store.lastFilter.SchemeID != "s1" || store.lastFilter.Status != "succeeded" || store.lastFilter.Cursor != 100 {
		t.Fatalf("unexpected filter: %+v", store.lastFilter)
	}
	var resp struct {
		Code int                   `json:"code"`
		Data RecognitionRecordPage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || len(resp.Data.Items) != 1 {
		t.Fatalf("unexpected response: %s", w.Body.String())
	}

	// Duplicate query parameter or bad pipeline must return 400.
	for _, q := range []string{"?pipeline=bad", "?user_id=abc", "?cursor=-1", "?device_id=a&device_id=b"} {
		w = httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests"+q, nil))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "40000") {
			t.Fatalf("query %s: status=%d body=%s", q, w.Code, w.Body.String())
		}
	}
}

func TestAdminRecognitionReprocessRoute(t *testing.T) {
	store := &stubRecAdminStore{
		reprocessRecord: RecognitionAdminRecord{ID: 42, Status: "processing", Pipeline: r.PipelineAudioASRLLM},
	}
	srv := &HTTPServer{recognition: NewRecognitionService(store)}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Set("admin_identity", AccessIdentity{UserID: 7, Roles: []string{"super_admin"}})
		c.Next()
	})
	engine.POST("/v1/admin/recognition/requests/:id/reprocess", srv.recognitionReprocess)

	// Empty body uses default reason and succeeds.
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/admin/recognition/requests/42/reprocess", nil))
	if w.Code != http.StatusOK || store.lastReprocess.TaskID != 42 || store.lastReprocess.Audit.Action != "recognition.reprocess" {
		t.Fatalf("status=%d body=%s mut=%+v", w.Code, w.Body.String(), store.lastReprocess)
	}

	// Invalid ID returns 400.
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/admin/recognition/requests/abc/reprocess", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d %s", w.Code, w.Body.String())
	}

	// Media unavailable maps to 409 / 40901 with actionable message.
	store.reprocessErr = r.ErrMediaUnavailable
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/admin/recognition/requests/42/reprocess", strings.NewReader(`{"reason":"测试新提示词"}`)))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "40901") {
		t.Fatalf("expected 409/40901, got %d %s", w.Code, w.Body.String())
	}
}

func TestAdminRecognitionRecordMediaURLPrivacyAndSigning(t *testing.T) {
	ossCfg := objstore.DefaultConfig()
	ossCfg.Enabled = true
	ossCfg.Endpoint = "https://oss-cn-shanghai.aliyuncs.com"
	ossCfg.Region = "cn-shanghai"
	ossCfg.Bucket = "private-rec"
	ossCfg.AccessKeyID = "test-ak"
	ossCfg.AccessKeySecret = "test-sk"
	ossClient, err := objstore.New(ossCfg)
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().UTC().Add(time.Hour)
	store := &stubRecAdminStore{
		mediaRow: r.MediaRecord{
			ID:           11,
			TaskID:       42,
			Role:         r.MediaRoleSource,
			Seq:          2,
			MediaType:    "image",
			Container:    r.ContainerJPEG,
			MimeType:     "image/jpeg",
			StorageScope: ossClient.Scope(),
			ObjectKey:    "rec/image_batch_llm/20261219/dev-1/pub/source/02.jpg",
			ExpiresAt:    &future,
		},
	}
	svc := NewRecognitionService(store)
	svc.SetStorageClient(func(context.Context) (*objstore.Client, error) { return ossClient, nil })
	var auditEvents []AuditEvent
	var auditErr error
	svc.SetAuditor(func(_ context.Context, ev AuditEvent) error {
		if auditErr != nil {
			return auditErr
		}
		auditEvents = append(auditEvents, ev)
		return nil
	})
	srv := &HTTPServer{recognition: svc}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Set(identityKey, AccessIdentity{UserID: 7, Email: "auditor@example.com", Roles: []string{"super_admin"}})
		c.Next()
	})
	engine.GET("/v1/admin/recognition/requests/:id/media/:media_id/url", srv.recognitionRecordMediaURL)

	// owner_only=true MUST be strictly denied and must not emit a view audit event.
	store.mediaOwnerOnly = true
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/42/media/11/url", nil))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "40300") {
		t.Fatalf("owner_only must be forbidden, got %d %s", w.Code, w.Body.String())
	}
	if len(auditEvents) != 0 {
		t.Fatalf("denied request must not emit media view audit, got %+v", auditEvents)
	}

	// owner_only=false returns a short-lived signed URL with Cache-Control: no-store
	// and writes an audit event with actor/task_id/media_id (strictly no signed URL).
	store.mediaOwnerOnly = false
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/42/media/11/url", nil))
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status=%d cc=%q body=%s", w.Code, w.Header().Get("Cache-Control"), w.Body.String())
	}
	var resp struct {
		Code int              `json:"code"`
		Data r.MediaURLResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || !strings.Contains(resp.Data.URL, "02.jpg") || resp.Data.Filename != "image-42-02.jpg" {
		t.Fatalf("unexpected url response: %s", w.Body.String())
	}
	if len(auditEvents) != 1 {
		t.Fatalf("expected 1 media view audit event, got %d", len(auditEvents))
	}
	ev := auditEvents[0]
	if ev.AdminUserID != 7 || ev.Action != "recognition.media.view" || ev.Resource != "recognition_task" || ev.ResourceID != "42" {
		t.Fatalf("unexpected audit event: %+v", ev)
	}
	if !strings.Contains(ev.After, `"task_id":42`) || !strings.Contains(ev.After, `"media_id":11`) {
		t.Fatalf("audit detail missing task_id/media_id: %s", ev.After)
	}
	if strings.Contains(ev.After, "https://") || strings.Contains(ev.After, "X-Amz") || strings.Contains(ev.After, "02.jpg") {
		t.Fatalf("audit detail must never contain signed URL or object key: %s", ev.After)
	}

	// Audit persistence failure must fail closed and refuse issuing the URL.
	auditErr = errors.New("audit db unavailable")
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/42/media/11/url", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("audit failure must block URL issuance, got %d %s", w.Code, w.Body.String())
	}
	auditErr = nil

	// Audio media is rejected even when not owner_only.
	store.mediaRow.MediaType = "audio"
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/42/media/11/url", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("audio media must not be exposed via image media endpoint, got %d", w.Code)
	}
	store.mediaRow.MediaType = "image"

	// Mismatched storage scope returns 409 / 40901.
	store.mediaRow.StorageScope = "different-scope"
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/42/media/11/url", nil))
	if w.Code != http.StatusConflict {
		t.Fatalf("scope mismatch must return 409, got %d %s", w.Code, w.Body.String())
	}
	store.mediaRow.StorageScope = ossClient.Scope()

	// Rate limit returns 429 once per-admin burst limit is exceeded.
	srv.mediaLimitMax = 2
	srv.mediaLimitWindow = time.Minute
	srv.mediaLimitBuckets = nil
	for i := 1; i <= 3; i++ {
		w = httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/42/media/11/url", nil))
		wantCode := http.StatusOK
		if i == 3 {
			wantCode = http.StatusTooManyRequests
		}
		if w.Code != wantCode {
			t.Fatalf("rate-limit request %d: got %d want %d body=%s", i, w.Code, wantCode, w.Body.String())
		}
	}
}

func TestAdminRecognitionMediaURLRedisRateLimitAtomic(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })

	ctx := context.Background()
	actorID := int64(987654321)
	key := "thingconnect:admin:rec-media-limit:987654321"
	_ = rdb.Del(ctx, key).Err()
	t.Cleanup(func() { _ = rdb.Del(context.Background(), key).Err() })

	srv := &HTTPServer{
		redis:            rdb,
		mediaLimitMax:    5,
		mediaLimitWindow: 200 * time.Millisecond,
	}
	gin.SetMode(gin.TestMode)

	// 1. Concurrent burst: exactly 5 allowed, 15 rejected, and key MUST have a finite TTL.
	var allowed atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/1/media/1/url", nil)
			if srv.allowAdminMediaURL(c, actorID) {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != 5 {
		t.Fatalf("concurrent atomic limit: got %d allowed, want 5", got)
	}
	pttl, err := rdb.PTTL(ctx, key).Result()
	if err != nil || pttl <= 0 || pttl > 250*time.Millisecond {
		t.Fatalf("expected finite PTTL within window, got pttl=%v err=%v", pttl, err)
	}

	// 2. Expiry reset: after window elapses, next request succeeds with a fresh TTL.
	time.Sleep(240 * time.Millisecond)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/1/media/1/url", nil)
	if !srv.allowAdminMediaURL(c, actorID) {
		t.Fatal("expected request after window expiry to be allowed")
	}

	// 3. Self-healing: if a pre-existing key has no TTL (PTTL == -1), Lua script restores expiry.
	if err := rdb.Set(ctx, key, "1", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if p, _ := rdb.PTTL(ctx, key).Result(); p >= 0 {
		t.Fatalf("setup expected no-TTL key, got pttl=%v", p)
	}
	c2, _ := gin.CreateTestContext(httptest.NewRecorder())
	c2.Request = httptest.NewRequest(http.MethodGet, "/v1/admin/recognition/requests/1/media/1/url", nil)
	if !srv.allowAdminMediaURL(c2, actorID) {
		t.Fatal("expected self-healed key count=2 <= 5 to be allowed")
	}
	if pttl, err = rdb.PTTL(ctx, key).Result(); err != nil || pttl <= 0 {
		t.Fatalf("expected Lua script to restore finite TTL on persistent key, got pttl=%v err=%v", pttl, err)
	}
}

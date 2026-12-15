package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	r "thing-connect/internal/recognition"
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
	if _, err := svc.Update(context.Background(), "dev-1", true, 200, &sec, 1, meta); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if store.lastMutation.Limit != 200 || store.lastMutation.MonthlyAudioSeconds == nil || *store.lastMutation.MonthlyAudioSeconds != 72000 {
		t.Fatalf("unexpected mutation: %+v", store.lastMutation)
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

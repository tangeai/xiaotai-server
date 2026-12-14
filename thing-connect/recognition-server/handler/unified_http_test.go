package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	r "thing-connect/internal/recognition"
)

type unifiedStubService struct {
	stubService
	negotiateReq  r.NegotiateRequest
	negotiateResp r.NegotiateResponse
	negotiateErr  error

	longReq  r.LongUploadRequest
	longTask r.Task
	longErr  error

	recordFilter r.RecordFilter
	records      []r.Task
	detail       r.RecordDetail
	segments     []r.TranscriptSegment
	mediaURL     r.MediaURLResult
	exportDoc    r.ExportDocument
	userErr      error
}

func (s *unifiedStubService) Negotiate(_ context.Context, _ r.Actor, _ string, req r.NegotiateRequest) (r.NegotiateResponse, error) {
	s.negotiateReq = req
	return s.negotiateResp, s.negotiateErr
}
func (s *unifiedStubService) SubmitLongAudio(_ context.Context, _ r.Actor, _ string, req r.LongUploadRequest) (r.Task, bool, error) {
	s.longReq = req
	return s.longTask, true, s.longErr
}
func (s *unifiedStubService) DeviceSegments(context.Context, r.Actor, string, string, int) ([]r.TranscriptSegment, error) {
	return s.segments, s.userErr
}
func (s *unifiedStubService) UserRecords(_ context.Context, _ r.Actor, f r.RecordFilter) ([]r.Task, error) {
	s.recordFilter = f
	return s.records, s.userErr
}
func (s *unifiedStubService) UserRecordDetail(context.Context, r.Actor, string) (r.RecordDetail, error) {
	return s.detail, s.userErr
}
func (s *unifiedStubService) UserRecordSegments(context.Context, r.Actor, string, int) ([]r.TranscriptSegment, error) {
	return s.segments, s.userErr
}
func (s *unifiedStubService) UserRecordMediaURL(context.Context, r.Actor, string, int64, string) (r.MediaURLResult, error) {
	return s.mediaURL, s.userErr
}
func (s *unifiedStubService) UserRecordExport(context.Context, r.Actor, string, string) (r.ExportDocument, error) {
	return s.exportDoc, s.userErr
}

func TestUnifiedDeviceNegotiateAndLongUploadRoutes(t *testing.T) {
	s := &unifiedStubService{
		negotiateResp: r.NegotiateResponse{
			ConfigRevision: 5,
			Pipelines: map[string]r.NegotiatePipelineResult{
				r.PipelineAudioASRLLM: {EffectiveEnabled: true},
			},
		},
		longTask: r.Task{PublicID: "0123456789abcdef0123456789abcdef", ID: "rec-1", Pipeline: r.PipelineAudioASRLLM, Status: "queued"},
	}
	e := engine(s)
	devAuth := "Bearer " + token(t, jwt.MapClaims{"device_id": "dev-1"})

	// Negotiate endpoint accepts audio_asr_llm capability declaration.
	negBody := `{"pipelines":["audio_asr_llm"],"audio_formats":[{"codec":"opus","container":"ogg","sample_rate_hz":16000,"channels":1}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/recognition/device/negotiate", strings.NewReader(negBody))
	req.Header.Set("Authorization", devAuth)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	if w.Code != http.StatusOK || len(s.negotiateReq.Pipelines) != 1 || s.negotiateReq.Pipelines[0] != r.PipelineAudioASRLLM {
		t.Fatalf("negotiate status=%d body=%s", w.Code, w.Body.String())
	}

	// Storage disabled maps to 503 / 50300 with actionable Chinese message.
	s.negotiateErr = r.ErrStorageDisabled
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/recognition/device/negotiate", strings.NewReader(negBody))
	req.Header.Set("Authorization", devAuth)
	e.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "50300") || !strings.Contains(w.Body.String(), "私有对象存储") {
		t.Fatalf("expected 503/50300 storage error, got %d %s", w.Code, w.Body.String())
	}

	// Explicit scheme_id upload routes to SubmitLongAudio with SHA256 computed.
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for k, v := range map[string]string{
		"request_id":      "meet-1",
		"config_revision": "5",
		"scheme_id":       "meeting_01",
		"media_type":      "audio",
		"audio_format":    "opus",
		"container":       "ogg",
		"sample_rate":     "16000",
		"channels":        "1",
	} {
		_ = form.WriteField(k, v)
	}
	part, _ := form.CreateFormFile("files", "meeting.ogg")
	_, _ = part.Write([]byte("OggS-fake-payload"))
	_ = form.Close()

	req = httptest.NewRequest(http.MethodPost, "/v1/recognition/requests", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", devAuth)
	w = httptest.NewRecorder()
	e.ServeHTTP(w, req)
	if w.Code != http.StatusAccepted || s.longReq.SchemeID != "meeting_01" || len(s.longReq.SHA256) != 64 || s.longReq.FileBytes != int64(len("OggS-fake-payload")) {
		t.Fatalf("long upload status=%d body=%s req=%+v", w.Code, w.Body.String(), s.longReq)
	}

	// Damaged media maps to 422 / 42200, unsupported media maps to 415 / 41500.
	for _, tc := range []struct {
		err          error
		status, code int
	}{{r.ErrDamagedMedia, 422, 42200}, {r.ErrUnsupportedMedia, 415, 41500}} {
		s.longErr = tc.err
		var b bytes.Buffer
		fw := multipart.NewWriter(&b)
		for k, v := range map[string]string{"request_id": "m2", "config_revision": "5", "scheme_id": "meeting_01", "media_type": "audio"} {
			_ = fw.WriteField(k, v)
		}
		p, _ := fw.CreateFormFile("files", "a.ogg")
		_, _ = p.Write([]byte("bad"))
		_ = fw.Close()
		req = httptest.NewRequest(http.MethodPost, "/v1/recognition/requests", &b)
		req.Header.Set("Content-Type", fw.FormDataContentType())
		req.Header.Set("Authorization", devAuth)
		w = httptest.NewRecorder()
		e.ServeHTTP(w, req)
		var out struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != tc.status || out.Code != tc.code {
			t.Fatalf("err=%v got %d/%d want %d/%d", tc.err, w.Code, out.Code, tc.status, tc.code)
		}
	}
}

func TestUnifiedUserRecordMediaAndExportRoutes(t *testing.T) {
	pubID := "0123456789abcdef0123456789abcdef"
	s := &unifiedStubService{
		records:  []r.Task{{Cursor: 99, PublicID: pubID, Pipeline: r.PipelineAudioASRLLM, Status: "succeeded"}},
		detail:   r.RecordDetail{Task: r.Task{PublicID: pubID, Status: "succeeded"}},
		segments: []r.TranscriptSegment{{Seq: 1, StartMS: 0, EndMS: 1000, Content: "你好"}},
		mediaURL: r.MediaURLResult{URL: "https://oss.example/signed", ExpiresAt: time.Now().Add(5 * time.Minute), Filename: "meeting.ogg", MimeType: "audio/ogg"},
		exportDoc: r.ExportDocument{
			Filename:    "AI会议纪要-20261214.md",
			ContentType: "text/markdown; charset=utf-8",
			Data:        []byte("# AI 会议纪要\n"),
		},
	}
	e := engine(s)
	userAuth := "Bearer " + token(t, jwt.MapClaims{"user_id": 42})

	// List with filters
	req := httptest.NewRequest(http.MethodGet, "/v1/recognition/records?pipeline=audio_asr_llm&min_duration_ms=60000&start_time=2026-12-01T00:00:00Z", nil)
	req.Header.Set("Authorization", userAuth)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	if w.Code != http.StatusOK || s.recordFilter.Pipeline != "audio_asr_llm" || s.recordFilter.MinDurationMS == nil || *s.recordFilter.MinDurationMS != 60000 {
		t.Fatalf("records status=%d body=%s filter=%+v", w.Code, w.Body.String(), s.recordFilter)
	}

	// Reject duplicate query keys or bad timestamps
	for _, bad := range []string{"?status=a&status=b", "?start_time=2026-12-01", "?min_duration_ms=-5"} {
		req = httptest.NewRequest(http.MethodGet, "/v1/recognition/records"+bad, nil)
		req.Header.Set("Authorization", userAuth)
		w = httptest.NewRecorder()
		e.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("bad query %s got %d", bad, w.Code)
		}
	}

	// Media URL & Export endpoints
	req = httptest.NewRequest(http.MethodGet, "/v1/recognition/records/"+pubID+"/media/7/url?disposition=attachment", nil)
	req.Header.Set("Authorization", userAuth)
	w = httptest.NewRecorder()
	e.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "https://oss.example/signed") {
		t.Fatalf("media url status=%d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/recognition/records/"+pubID+"/export?format=md", nil)
	req.Header.Set("Authorization", userAuth)
	w = httptest.NewRecorder()
	e.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment;") || !strings.Contains(w.Body.String(), "# AI 会议纪要") {
		t.Fatalf("export status=%d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
	}

	// Device JWT cannot access user-only /records routes.
	devAuth := "Bearer " + token(t, jwt.MapClaims{"device_id": "dev-1"})
	req = httptest.NewRequest(http.MethodGet, "/v1/recognition/records", nil)
	req.Header.Set("Authorization", devAuth)
	w = httptest.NewRecorder()
	e.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("device JWT reached user /records: %d", w.Code)
	}
}

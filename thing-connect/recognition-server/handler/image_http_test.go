package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	r "thing-connect/internal/recognition"
)

type imageStub struct {
	stubService
	req      r.ImageBatchRequest
	contents [][]byte
	paths    []string
	task     r.Task
	fresh    bool
	err      error
	calls    int
}

func (s *imageStub) SubmitImageBatch(_ context.Context, a r.Actor, id string, req r.ImageBatchRequest) (r.Task, bool, error) {
	s.calls++
	s.req = req
	s.contents, s.paths = nil, nil
	for _, f := range req.Files {
		b, _ := io.ReadAll(io.NewSectionReader(f.File, 0, f.Bytes))
		s.contents = append(s.contents, b)
		s.paths = append(s.paths, f.File.Name())
	}
	return s.task, s.fresh, s.err
}

type imageForm struct {
	fields map[string][]string
	files  []string // field name per file
	data   [][]byte
}

func (f imageForm) build(t *testing.T) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, vs := range f.fields {
		for _, v := range vs {
			_ = w.WriteField(k, v)
		}
	}
	for i, field := range f.files {
		p, _ := w.CreateFormFile(field, "photo.jpg")
		_, _ = p.Write(f.data[i])
	}
	_ = w.Close()
	return &body, w.FormDataContentType()
}

func baseImageFields() map[string][]string {
	return map[string][]string{"request_id": {"img-1"}, "config_revision": {"8"}, "media_type": {"image"}, "scheme_id": {"image-general"}}
}

func postImages(t *testing.T, e http.Handler, f imageForm) *httptest.ResponseRecorder {
	t.Helper()
	body, ct := f.build(t)
	req := httptest.NewRequest(http.MethodPost, "/v1/recognition/requests", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+token(t, jwt.MapClaims{"device_id": "dev-1"}))
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

func TestImageUploadRoutesMultipleFilesInOrderWithQuestionAndTrigger(t *testing.T) {
	s := &imageStub{task: r.Task{ID: "img-1", Pipeline: r.PipelineImageBatchLLM, Status: "queued"}, fresh: true}
	e := engine(s)
	f := baseImageFields()
	f["question"], f["trigger"] = []string{"桌上有什么？"}, []string{"voice"}
	w := postImages(t, e, imageForm{fields: f, files: []string{"files", "files", "files"}, data: [][]byte{[]byte("one"), []byte("second"), []byte("3")}})
	if w.Code != http.StatusAccepted {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if s.calls != 1 || s.req.ID != "img-1" || s.req.Revision != 8 || s.req.SchemeID != "image-general" || s.req.Question != "桌上有什么？" || s.req.Trigger != "voice" {
		t.Fatalf("request not passed through: %+v", s.req)
	}
	if len(s.contents) != 3 || string(s.contents[0]) != "one" || string(s.contents[1]) != "second" || string(s.contents[2]) != "3" {
		t.Fatalf("file order/content: %q", s.contents)
	}
	if s.req.Files[0].SHA256 == "" || s.req.Files[0].SHA256 == s.req.Files[1].SHA256 || s.req.Files[1].Bytes != 6 {
		t.Fatalf("raw hash/size: %+v", s.req.Files)
	}
	for _, p := range s.paths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("temp file left behind: %s", p)
		}
	}
	// Replay answers 200.
	s.fresh = false
	if w := postImages(t, e, imageForm{fields: baseImageFields(), files: []string{"files"}, data: [][]byte{[]byte("x")}}); w.Code != http.StatusOK {
		t.Fatalf("replay status %d", w.Code)
	}
}

func TestImageUploadAllowsOmittedSchemeForDefaultScheme(t *testing.T) {
	s := &imageStub{task: r.Task{ID: "img-1"}, fresh: true}
	f := baseImageFields()
	delete(f, "scheme_id")
	if w := postImages(t, engine(s), imageForm{fields: f, files: []string{"files"}, data: [][]byte{[]byte("x")}}); w.Code != http.StatusAccepted || s.req.SchemeID != "" || s.calls != 1 {
		t.Fatalf("status %d req %+v", w.Code, s.req)
	}
}

func TestImageUploadRejectsMalformedRequestsBeforeTheService(t *testing.T) {
	e := func() (*imageStub, http.Handler) { s := &imageStub{}; return s, engine(s) }
	one := []byte("x")
	cases := map[string]struct {
		form   imageForm
		status int
	}{
		"no files":           {imageForm{fields: baseImageFields()}, 400},
		"other field name":   {imageForm{fields: baseImageFields(), files: []string{"image"}, data: [][]byte{one}}, 400},
		"mixed field names":  {imageForm{fields: baseImageFields(), files: []string{"files", "photo"}, data: [][]byte{one, one}}, 400},
		"duplicate question": {imageForm{fields: func() map[string][]string { f := baseImageFields(); f["question"] = []string{"a", "b"}; return f }(), files: []string{"files"}, data: [][]byte{one}}, 400},
		"bad revision":       {imageForm{fields: func() map[string][]string { f := baseImageFields(); f["config_revision"] = []string{"x"}; return f }(), files: []string{"files"}, data: [][]byte{one}}, 400},
		"empty file":         {imageForm{fields: baseImageFields(), files: []string{"files"}, data: [][]byte{{}}}, 400},
	}
	for name, c := range cases {
		s, h := e()
		if w := postImages(t, h, c.form); w.Code != c.status || s.calls != 0 {
			t.Errorf("%s: status %d calls %d body %s", name, w.Code, s.calls, w.Body.String())
		}
	}
	// 17 files exceeds the platform hard cap.
	s, h := e()
	var files []string
	var data [][]byte
	for i := 0; i < r.MaxImageBatchFiles+1; i++ {
		files, data = append(files, "files"), append(data, one)
	}
	if w := postImages(t, h, imageForm{fields: baseImageFields(), files: files, data: data}); w.Code != 400 || s.calls != 0 {
		t.Fatalf("over cap: %d calls %d", w.Code, s.calls)
	}
}

func TestImageUploadEnforcesPerFileAndBatchByteLimits(t *testing.T) {
	s := &imageStub{}
	e := engine(s)
	big := bytes.Repeat([]byte("a"), int(r.MaxImageFileBytes)+1)
	w := postImages(t, e, imageForm{fields: baseImageFields(), files: []string{"files"}, data: [][]byte{big}})
	if w.Code != http.StatusRequestEntityTooLarge || s.calls != 0 || !strings.Contains(w.Body.String(), "40000") {
		t.Fatalf("single file over 10 MiB: %d %s", w.Code, w.Body.String())
	}
	chunk := bytes.Repeat([]byte("b"), int(r.MaxImageFileBytes))
	w = postImages(t, e, imageForm{fields: baseImageFields(), files: []string{"files", "files", "files"}, data: [][]byte{chunk, chunk, chunk}})
	if w.Code != http.StatusRequestEntityTooLarge || s.calls != 0 {
		t.Fatalf("batch over 24 MiB: %d %s", w.Code, w.Body.String())
	}
}

func TestImageUploadMapsServiceErrors(t *testing.T) {
	cases := []struct {
		err          error
		status, code int
	}{
		{r.ErrQuota, 429, 429},
		{r.ErrDamagedMedia, 422, 42200},
		{r.ErrUnsupportedMedia, 415, 41500},
		{r.ErrTooLarge, 413, 40000},
		{r.ErrInvalid, 400, 40000},
		{r.ErrConflict, 409, 40901},
		{r.ErrDisabled, 409, 40901},
		{r.ErrStorageDisabled, 503, 50300},
		{r.ErrUnavailable, 503, 50300},
		{r.ErrUnbound, 410, 6006},
	}
	for _, c := range cases {
		s := &imageStub{err: c.err}
		w := postImages(t, engine(s), imageForm{fields: baseImageFields(), files: []string{"files"}, data: [][]byte{[]byte("x")}})
		var out struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != c.status || out.Code != c.code || out.Msg == "" {
			t.Errorf("%v: got %d/%d want %d/%d", c.err, w.Code, out.Code, c.status, c.code)
		}
		if strings.Contains(out.Msg, "音频") {
			t.Errorf("%v: image errors must not talk about audio: %s", c.err, out.Msg)
		}
	}
}

func TestImageUploadRejectsUserTokens(t *testing.T) {
	s := &imageStub{}
	body, ct := imageForm{fields: baseImageFields(), files: []string{"files"}, data: [][]byte{[]byte("x")}}.build(t)
	req := httptest.NewRequest(http.MethodPost, "/v1/recognition/requests", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+token(t, jwt.MapClaims{"user_id": 9}))
	w := httptest.NewRecorder()
	engine(s).ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || s.calls != 0 {
		t.Fatalf("user upload must stay unavailable in phase one: %d", w.Code)
	}
}

func TestAudioUploadPathsStayUnchanged(t *testing.T) {
	// media_type=audio without scheme_id still needs exactly one file.
	s := &imageStub{}
	f := map[string][]string{"request_id": {"a1"}, "config_revision": {"1"}, "media_type": {"audio"}, "audio_format": {"wav"}}
	body, ct := imageForm{fields: f, files: []string{"files", "files"}, data: [][]byte{[]byte("a"), []byte("b")}}.build(t)
	req := httptest.NewRequest(http.MethodPost, "/v1/recognition/requests", body)
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+token(t, jwt.MapClaims{"device_id": "dev-1"}))
	w := httptest.NewRecorder()
	engine(s).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || s.submitted != 0 || s.calls != 0 {
		t.Fatalf("two audio files must still be rejected: %d", w.Code)
	}
}

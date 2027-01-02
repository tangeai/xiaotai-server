package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"thing-connect/call-server/apiresp"
	"thing-connect/internal/config"
)

func TestInternalUnbindCredential(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, key, header string
		status, code      int
	}{
		{"disabled", "", "", http.StatusOK, apiresp.ErrInternalCredential},
		{"missing", "expected-key", "", http.StatusOK, apiresp.ErrInternalCredential},
		{"short", "expected-key", "wrong", http.StatusOK, apiresp.ErrInternalCredential},
		{"same length", "expected-key", "expected-kex", http.StatusOK, apiresp.ErrInternalCredential},
		{"valid reaches body validation", "expected-key", "expected-key", http.StatusOK, apiresp.ErrBadParam},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &Server{cfg: &config.Config{Internal: config.InternalCfg{Key: tc.key}}}
			router := gin.New()
			router.POST("/", server.postInternalUnbind)
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/", nil)

			request.Header.Set("X-Internal-Key", tc.header)
			router.ServeHTTP(recorder, request)

			if recorder.Code != tc.status {
				t.Fatalf("HTTP=%d, want %d", recorder.Code, tc.status)
			}
			var response struct {
				Code int `json:"code"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Code != tc.code {
				t.Fatalf("code=%d, want %d", response.Code, tc.code)
			}
		})
	}
}

package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/service"
)

func TestForceUnbindRejectsInvalidRequestsBeforeMutation(t *testing.T) {
	const good = `{"device_id":"device","expected_user_id":42}`
	for _, tc := range []struct {
		name, configured, key, body string
		status                      int
	}{
		{"missing configuration", "", "", good, 403},
		{"unconfigured with header", "", "key", good, 403},
		{"missing key", "key", "", good, 403},
		{"wrong key", "key", "bad", good, 403},
		{"empty body", "key", "key", "", 400},
		{"missing device", "key", "key", `{"expected_user_id":42}`, 400},
		{"empty device", "key", "key", `{"device_id":"  ","expected_user_id":42}`, 400},
		{"missing owner", "key", "key", `{"device_id":"device"}`, 400},
		{"zero owner", "key", "key", `{"device_id":"device","expected_user_id":0}`, 400},
		{"negative owner", "key", "key", `{"device_id":"device","expected_user_id":-1}`, 400},
		{"decimal", "key", "key", `{"device_id":"device","expected_user_id":1.5}`, 400},
		{"string", "key", "key", `{"device_id":"device","expected_user_id":"42"}`, 400},
		{"trailing data", "key", "key", good + "{}", 400},
		{"target override", "key", "key", `{"device_id":"device","expected_user_id":42,"cleanup_targets":["ai"]}`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			RegisterForceUnbind(r, tc.configured, &service.BindService{}, nil)
			req := httptest.NewRequest(http.MethodPost, "/v1/internal/devices/force-unbind", strings.NewReader(tc.body))
			if tc.key != "" {
				req.Header.Set("X-Internal-Key", tc.key)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Errorf("status=%d body=%s", w.Code, w.Body)
			}
		})
	}
}

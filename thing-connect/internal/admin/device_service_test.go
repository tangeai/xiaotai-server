package admin

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeUnbinder struct {
	id     string
	owner  int64
	result ForceUnbindResult
	err    error
}

func (f *fakeUnbinder) ForceUnbind(_ context.Context, id string, owner int64) (ForceUnbindResult, error) {
	f.id, f.owner = id, owner
	return f.result, f.err
}

type deviceAudit struct {
	events []AuditEvent
	err    error
}

func (a *deviceAudit) Audit(_ context.Context, event AuditEvent) error {
	a.events = append(a.events, event)
	return a.err
}

func TestDeviceServiceForceUnbindAudit(t *testing.T) {
	u := &fakeUnbinder{result: ForceUnbindResult{"device-1", true, []string{"voip"}}}
	a := &deviceAudit{}
	svc := NewDeviceService(u, a)
	input := ForceUnbindInput{
		DeviceID: " device-1 ", ExpectedUserID: 42, Reason: " owner requested ",
		Actor:     AccessIdentity{UserID: 7, Roles: []string{"operator", "auditor"}},
		RequestID: "request-1", Method: "POST", Path: "/v1/admin/devices/device-1/force-unbind",
		ClientIP: "127.0.0.1", UserAgent: "test-agent",
	}
	if _, err := svc.ForceUnbind(context.Background(), ForceUnbindInput{}); !errors.Is(err, ErrInvalidDeviceCommand) || u.id != "" || len(a.events) != 0 {
		t.Fatal("invalid request reached unbinder or audit")
	}
	oversized := input
	oversized.Reason = strings.Repeat("字", 513)
	if _, err := svc.ForceUnbind(context.Background(), oversized); !errors.Is(err, ErrInvalidDeviceCommand) || u.id != "" {
		t.Fatal("oversized audit reached unbinder")
	}
	got, err := svc.ForceUnbind(context.Background(), input)
	if err != nil || u.id != "device-1" || u.owner != 42 || len(got.CleanupTargets) != 1 || got.CleanupTargets[0] != "voip" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
	want := AuditEvent{
		AdminUserID: 7, RoleCodes: "operator,auditor", RequestID: "request-1", Method: "POST", Path: input.Path,
		HTTPStatus: 200, Action: "device.unbind", Resource: "device", ResourceID: "device-1", Reason: "owner requested",
		Before: `{"user_id":42}`, After: `{"user_id":0}`, ClientIP: "127.0.0.1", UserAgent: "test-agent", Success: true,
	}
	if len(a.events) != 1 || a.events[0] != want {
		t.Fatalf("audit=%+v", a.events)
	}
	var logs bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	a.err = errors.New("audit storage unavailable")
	if _, err := svc.ForceUnbind(context.Background(), input); !errors.Is(err, a.err) {
		t.Errorf("audit error=%v", err)
	}
	if !strings.Contains(logs.String(), `"err":"audit storage unavailable"`) {
		t.Errorf("audit cause missing from log: %s", &logs)
	}
}

func TestForceUnbindAdminHTTP(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	maxID := strings.Repeat("字", 64)
	for _, tc := range []struct {
		name, id string
		result   ForceUnbindResult
		err      error
		status   int
	}{
		{"missing", "device-1", ForceUnbindResult{}, ErrNotFound, 404},
		{"conflict", "device-1", ForceUnbindResult{}, ErrConflict, 409},
		{"timeout", "device-1", ForceUnbindResult{}, context.DeadlineExceeded, 500},
		{"wrong device", "device-1", ForceUnbindResult{"other", true, []string{}}, nil, 500},
		{"not confirmed", "device-1", ForceUnbindResult{"device-1", false, []string{}}, nil, 500},
		{"no targets field", "device-1", ForceUnbindResult{"device-1", true, nil}, nil, 500},
		{"core", "device-1", ForceUnbindResult{"device-1", true, []string{}}, nil, 200},
		{"limit", maxID, ForceUnbindResult{maxID, true, []string{}}, nil, 200},
		{"too long", maxID + "a", ForceUnbindResult{maxID + "a", true, []string{}}, nil, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &deviceAudit{}
			u := &fakeUnbinder{result: tc.result, err: tc.err}
			s := &HTTPServer{devices: NewDeviceService(u, a)}
			logs.Reset()
			r := gin.New()
			r.POST("/v1/admin/devices/:device_id/force-unbind", func(c *gin.Context) {
				c.Set(identityKey, AccessIdentity{UserID: 7})
				s.forceUnbind(c)
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/admin/devices/"+tc.id+"/force-unbind", strings.NewReader(`{"expected_user_id":42,"reason":"test","confirm":true}`)))
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
			}
			if tc.status == 400 && u.id != "" {
				t.Fatal("invalid device ID reached user-server")
			}
			if tc.status == 500 && tc.err != nil && (!strings.Contains(logs.String(), tc.err.Error()) || strings.Contains(w.Body.String(), tc.err.Error()) || !strings.Contains(w.Body.String(), `"code":50000`)) {
				t.Fatal("server error not logged or exposed to client")
			}
			if tc.status == 200 {
				if len(a.events) != 1 || !strings.Contains(w.Body.String(), `"cleanup_targets":[]`) {
					t.Fatalf("audit=%v response=%s", a.events, w.Body)
				}
			} else if len(a.events) != 0 {
				t.Fatalf("unexpected audit=%v", a.events)
			}
		})
	}
}

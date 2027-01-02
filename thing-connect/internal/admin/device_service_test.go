package admin

import (
	"context"
	"errors"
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
	a.err = errors.New("audit failed")
	if _, err := svc.ForceUnbind(context.Background(), input); !errors.Is(err, a.err) {
		t.Errorf("audit error=%v", err)
	}
}

func TestForceUnbindAdminHTTP(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result ForceUnbindResult
		err    error
		status int
	}{
		{"missing", ForceUnbindResult{}, ErrNotFound, 404},
		{"conflict", ForceUnbindResult{}, ErrConflict, 409},
		{"timeout", ForceUnbindResult{}, context.DeadlineExceeded, 500},
		{"wrong device", ForceUnbindResult{"other", true, []string{}}, nil, 500},
		{"not confirmed", ForceUnbindResult{"device-1", false, []string{}}, nil, 500},
		{"no targets field", ForceUnbindResult{"device-1", true, nil}, nil, 500},
		{"core", ForceUnbindResult{"device-1", true, []string{}}, nil, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &deviceAudit{}
			s := &HTTPServer{devices: NewDeviceService(&fakeUnbinder{result: tc.result, err: tc.err}, a)}
			r := gin.New()
			r.POST("/v1/admin/devices/:device_id/force-unbind", func(c *gin.Context) {
				c.Set(identityKey, AccessIdentity{UserID: 7})
				s.forceUnbind(c)
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/admin/devices/device-1/force-unbind", strings.NewReader(`{"expected_user_id":42,"reason":"test","confirm":true}`)))
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s", w.Code, w.Body)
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

package userclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"thing-connect/internal/admin"
)

func TestUnbinderRejectsInvalidConfig(t *testing.T) {
	for _, base := range []string{"", "file:///tmp/user", "http://user:pwd@localhost", "http://host?key=x", "http://host#fragment", "http://host#", "http://host/path#", "http://host?"} {
		if _, err := NewUnbinder(base, "internal"); err == nil {
			t.Errorf("accepted base %q", base)
		}
	}
	if _, err := NewUnbinder("http://localhost", ""); err == nil {
		t.Error("accepted empty key")
	}
}

func TestUnbinderRejectsUnconfirmedResponses(t *testing.T) {
	for _, body := range []string{"", `{"code":50000}`, `{"code":200}{}`, `{"code":200}` + strings.Repeat(" ", 4096)} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) }))
		u, err := NewUnbinder(srv.URL, "internal")
		if err != nil {
			t.Fatal(err)
		}
		_, err = u.ForceUnbind(context.Background(), "device", 42)
		srv.Close()
		if err == nil {
			t.Error("accepted invalid response")
		}
	}
}

type auditCounter struct{ calls int }

func (a *auditCounter) Audit(context.Context, admin.AuditEvent) error {
	a.calls++
	return nil
}

func TestUnbinderBusinessErrorsRequireMatchingEnvelope(t *testing.T) {
	const key = "internal-key-for-unbind"
	const missing = `{"code":404,"msg":"private-detail"}`
	const conflict = `{"code":409}`
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"old user route", 404, "404 page not found", nil},
		{"gateway", 404, "<html>private-detail</html>", nil},
		{"non JSON conflict", 409, "private-detail", nil},
		{"wrong code 404", 404, conflict, nil},
		{"wrong code 409", 409, missing, nil},
		{"missing code", 409, "{}", nil},
		{"trailing data", 404, missing + "{}", nil},
		{"oversize 404", 404, missing + strings.Repeat(" ", maxResponse-len(missing)+1), nil},
		{"oversize 409", 409, conflict + strings.Repeat(" ", maxResponse-len(conflict)+1), nil},
		{"forbidden", 403, key + " private-detail", nil},
		{"server error", 500, missing, nil},
		{"bad success", 200, missing, nil},
		{"missing at limit", 404, missing + strings.Repeat(" ", maxResponse-len(missing)), admin.ErrNotFound},
		{"conflict", 409, conflict, admin.ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			u, err := NewUnbinder(srv.URL, key)
			if err != nil {
				t.Fatal(err)
			}
			var audit auditCounter
			_, err = admin.NewDeviceService(u, &audit).ForceUnbind(context.Background(), admin.ForceUnbindInput{
				DeviceID: "device", ExpectedUserID: 42, Reason: "test", Actor: admin.AccessIdentity{UserID: 7},
			})
			if audit.calls != 0 || err == nil || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "private-detail") {
				t.Fatal("missing error, leaked data or unexpected success audit")
			}
			if tc.want != nil {
				if !errors.Is(err, tc.want) {
					t.Fatalf("error=%v, want %v", err, tc.want)
				}
			} else if errors.Is(err, admin.ErrNotFound) || errors.Is(err, admin.ErrConflict) || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", tc.status)) {
				t.Fatalf("unexpected error=%v", err)
			}
		})
	}
}

func TestUnbinderRedactsInvalidRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/%zz-"+r.Header.Get("X-Internal-Key"))
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()
	u, err := NewUnbinder(srv.URL, "private-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = u.ForceUnbind(context.Background(), "device", 42); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("invalid redirect accepted or sensitive Location exposed")
	}
}

func TestUnbinderNoRedirectAndBoundedWait(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect/v1/internal/devices/force-unbind":
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		case "/v1/internal/devices/force-unbind":
			<-release
		default:
			t.Error("followed redirect")
		}
	}))
	defer srv.Close()
	defer close(release)
	u, err := NewUnbinder(srv.URL+"/redirect/", "internal")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = u.ForceUnbind(context.Background(), "device", 42); err == nil {
		t.Error("accepted redirect")
	}
	u, err = NewUnbinder(srv.URL, "internal")
	if err != nil {
		t.Fatal(err)
	}
	client := u.(*unbinder).client
	if client.Timeout <= 0 || client.Timeout > 10*time.Second {
		t.Fatalf("timeout=%s", client.Timeout)
	}
	client.Timeout = 50 * time.Millisecond
	if _, err = u.ForceUnbind(context.Background(), "device", 42); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error=%v", err)
	}
}

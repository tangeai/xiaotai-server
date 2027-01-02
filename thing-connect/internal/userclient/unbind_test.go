package userclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUnbinderRejectsInvalidConfig(t *testing.T) {
	for _, base := range []string{"", "file:///tmp/user", "http://user:pwd@localhost", "http://host?key=x", "http://host#fragment"} {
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

package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDefaultUserPagesServeClientEntriesWithoutAPIFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()

	for _, entry := range []string{"console", "player"} {
		if err := os.Mkdir(filepath.Join(dir, entry), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, entry, "index.html"), []byte(entry), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := gin.New()
	if err := registerUserPages(r, dir); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/login", "/register", "/forgot-password", "/devices", "/bind", "/player", "/contacts", "/agent", "/room", "/account", "/legal", "/history", "/recognition", "/notifications"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path+"?device_id=old-device", nil))
		want := "console"
		if path == "/player" {
			want = "player"
		}
		if w.Code != 200 || w.Body.String() != want || w.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, "/", nil))
		if w.Code != 302 || w.Header().Get("Location") != "/login" {
			t.Fatalf("default root: %d %s", w.Code, w.Header().Get("Location"))
		}
	}
	for old, target := range map[string]string{
		"/static/public-guide.html": "/getting-started",
		"/static/app/index.html":    "/devices",
		"/static/auth.html":         "/login",
		"/static/bind.html":         "/bind",
		"/static/devices.html":      "/devices",
		"/static/contacts.html":     "/contacts",
		"/static/index.html":        "/",
		"/static/boards.html":       "/boards",
		"/static/agent.html":        "/agent",
		"/static/room.html":         "/room",
		"/static/player.html":       "/player",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", old+"?device_id=A%2FB", nil))
		if w.Code != 302 || w.Header().Get("Location") != target+"?device_id=A%2FB" {
			t.Fatalf("legacy page %s: %d %s", old, w.Code, w.Header().Get("Location"))
		}
	}
	for _, path := range []string{"/v1/missing", "/v1/internal/missing", "/missing"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatalf("%s must not resolve to a page: %d", path, w.Code)
		}
	}
}
func TestUserPagesRequireBuildArtifact(t *testing.T) {
	if err := registerUserPages(gin.New(), t.TempDir()); err == nil {
		t.Fatal("missing frontend build must be detected")
	}
}

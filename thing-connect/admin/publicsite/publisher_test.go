package publicsite

import (
	"context"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/boardcatalog"
	"thing-connect/internal/sitebrand"
)

func TestPublishUnlistsAndPreservesLastCompleteSite(t *testing.T) {
	ctx := context.Background()
	b := boardcatalog.Board{Name: "归档板", DetailSlug: "test-board"}
	view := boardcatalog.Snapshot{Listed: []boardcatalog.Board{b}, Details: map[string]boardcatalog.Board{b.DetailSlug: b}}
	var failure error
	site, err := sitebrand.New(sitebrand.Config{Name: "官网", PublicURL: "https://site.example"})
	if err != nil {
		t.Fatal(err)
	}
	p := Publisher{Root: t.TempDir(), Source: "../../www", Site: site, Snapshot: func(context.Context) (boardcatalog.Snapshot, error) { return view, failure }}
	publish := func() {
		t.Helper()
		if err := p.Publish(ctx); err != nil {
			t.Fatal(err)
		}
	}
	contains := func(path, word string, want bool) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(p.Root, "www", path))
		if err != nil || strings.Contains(string(raw), word) != want {
			t.Fatalf("%s should contain %q = %v: %v", path, word, want, err)
		}
	}
	publish()
	contains("index.html", "归档板", true)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Header("Content-Security-Policy", "default-src 'self'")
	})
	ServePublished(router, filepath.Join(p.Root, "www"))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	const wantPolicy = "default-src 'self'; frame-src https://player.bilibili.com https://www.bilibili.com/blackboard/webplayer/mbplayer.html"
	if policy := response.Header().Get("Content-Security-Policy"); response.Code != http.StatusOK || policy != wantPolicy {
		t.Fatalf("published homepage response = %d, frame policy = %q", response.Code, policy)
	}
	for _, asset := range []string{"simulator-desktop.png", "simulator-desktop-en.png"} {
		file, err := os.Open(filepath.Join(p.Root, "www", "site-assets", "images", asset))
		if err != nil {
			t.Fatal(err)
		}
		image, err := png.DecodeConfig(file)
		_ = file.Close()
		if err != nil || image.Width == 0 || image.Height == 0 {
			t.Fatalf("invalid published screenshot %s: %v", asset, err)
		}
	}
	view.Listed = nil
	publish()
	contains("index.html", "归档板", false)
	contains("boards/index.html", "归档板", false)
	contains("boards/test-board/index.html", "归档板", true)
	contains("sitemap.xml", "/boards/test-board", true)
	previous := p.lastTarget
	publish()
	if previous != p.lastTarget {
		t.Fatal("identical snapshot regenerated")
	}
	foreign, err := os.MkdirTemp(p.Root, "external-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "index.html"), []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(p.Root, "www")
	if err := os.Remove(current); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, current); err != nil {
		t.Fatal(err)
	}
	publish()
	contains("index.html", "external", false)
	if _, err := os.Stat(filepath.Join(p.Root, previous)); !os.IsNotExist(err) {
		t.Fatal("obsolete build retained", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Fatal("external target removed", err)
	}
	orphan, err := os.MkdirTemp(p.Root, ".website-")
	if err != nil {
		t.Fatal(err)
	}
	publish()
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatal("orphan retained", err)
	}
	failure = errors.New("database unavailable")
	if err := p.Publish(ctx); err == nil {
		t.Fatal("expected failure")
	}
	contains("boards/test-board/index.html", "归档板", true)
	failure = nil
	delete(view.Details, b.DetailSlug)
	publish()
	if _, err := os.Stat(filepath.Join(p.Root, "www", "boards/test-board/index.html")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

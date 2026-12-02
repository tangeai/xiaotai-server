package publicsite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

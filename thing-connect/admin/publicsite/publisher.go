package publicsite

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"golang.org/x/sys/unix"
	"thing-connect/internal/boardcatalog"
	"thing-connect/internal/sitebrand"
)

// Publisher installs a complete document root with one atomic rename.
type Publisher struct {
	Root, Source string
	Site         *sitebrand.State
	Snapshot     func(context.Context) (boardcatalog.Snapshot, error)
	mu           sync.Mutex
	lastDigest   [32]byte
	lastTarget   string
}

func (p *Publisher) Publish(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	lock, err := os.OpenFile(filepath.Join(p.Root, ".www.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	current := filepath.Join(p.Root, "www")
	old, err := os.Readlink(current)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	view, err := p.Snapshot(ctx)
	if err != nil {
		return err
	}
	brand := p.Site.Current()
	input, err := json.Marshal([]any{view, brand})
	if err != nil {
		return err
	}
	digest := sha256.Sum256(input)
	if old == p.lastTarget && p.lastTarget != "" && digest == p.lastDigest {
		if _, err := os.Stat(filepath.Join(current, "index.html")); err == nil {
			p.cleanPrevious(old)
			return nil
		}
	}
	dir, err := os.MkdirTemp(p.Root, ".website-")
	if err != nil {
		return err
	}
	switched := false
	defer func() {
		if !switched {
			_ = os.RemoveAll(dir)
		}
	}()
	site, err := sitebrand.New(brand.Config)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(brand.Config)
	if err != nil {
		return err
	}
	if err = site.Apply(raw, brand.Revision); err != nil {
		return err
	}
	router := gin.New()
	if err = RegisterPublicPages(router, filepath.Join(p.Source, "templates"), site, boardcatalog.New(view)); err != nil {
		return err
	}
	paths := []string{"/", "/boards", "/getting-started", "/faq", "/robots.txt"}
	if brand.PublicURL != "" {
		paths = append(paths, "/sitemap.xml")
	}
	for _, tutorial := range publicTutorials {
		paths = append(paths, tutorial.Path)
	}
	for slug := range view.Details {
		if !boardcatalog.ValidSlug(slug) {
			return fmt.Errorf("invalid public board slug %q", slug)
		}
		paths = append(paths, "/boards/"+slug)
	}
	for _, url := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, url, nil).WithContext(ctx))
		if res.Code != http.StatusOK {
			return fmt.Errorf("render %s: %d", url, res.Code)
		}
		name := strings.TrimPrefix(url, "/")
		if filepath.Ext(name) == "" {
			name = filepath.Join(name, "index.html")
		}
		if err = writePublicFile(dir, name, res.Body.Bytes()); err != nil {
			return err
		}
	}
	assets := os.DirFS(filepath.Join(p.Source, "assets"))
	err = fs.WalkDir(assets, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unexpected asset %s", path)
		}
		data, err := fs.ReadFile(assets, path)
		if err != nil {
			return err
		}
		return writePublicFile(dir, filepath.Join("site-assets", path), data)
	})
	if err != nil {
		return err
	}
	// The service may run with umask 077. Only the finished public tree is readable by Nginx.
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.Chmod(path, 0755)
		}
		return os.Chmod(path, 0644)
	})
	if err != nil {
		return err
	}
	next := filepath.Join(dir, ".next")
	target := filepath.Base(dir)
	if err = os.Symlink(target, next); err != nil {
		return err
	}
	if err = os.Rename(next, current); err != nil {
		return err
	}
	switched = true
	p.lastTarget, p.lastDigest = target, digest
	p.cleanPrevious(target)
	return nil
}

// The publication lock covers this sweep, including concurrent publishers.
// Only directories matching os.MkdirTemp's numeric suffix belong to us.
func (p *Publisher) cleanPrevious(current string) {
	entries, err := os.ReadDir(p.Root)
	if err != nil {
		slog.Warn("cannot list previous website builds", "err", err)
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		suffix, generated := strings.CutPrefix(name, ".website-")
		if !generated || !entry.IsDir() || name == current {
			continue
		}
		if _, err := strconv.ParseUint(suffix, 10, 32); err != nil {
			continue
		}
		if err := os.RemoveAll(filepath.Join(p.Root, name)); err != nil {
			slog.Warn("cannot remove previous website build", "directory", name, "err", err)
		}
	}
}

func writePublicFile(root, name string, data []byte) error {
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// ServePublished also serves the document root to installations that proxy public paths to Admin.
func ServePublished(r *gin.Engine, root string) {
	serve := func(name string) gin.HandlerFunc {
		return func(c *gin.Context) {
			file := name
			if name == "boards/:slug" {
				slug := c.Param("slug")
				if !boardcatalog.ValidSlug(slug) {
					c.Status(http.StatusNotFound)
					return
				}
				file = filepath.Join("boards", slug, "index.html")
			}
			c.Header("Cache-Control", "no-cache")
			if policy := c.Writer.Header().Get("Content-Security-Policy"); policy != "" {
				c.Header("Content-Security-Policy", policy+"; frame-src https://player.bilibili.com")
			}
			c.File(filepath.Join(root, file))
		}
	}
	for _, url := range []string{"/", "/boards", "/faq", "/getting-started"} {
		r.Match([]string{"GET", "HEAD"}, url, serve(filepath.Join(url, "index.html")))
	}
	for _, tutorial := range publicTutorials {
		r.Match([]string{"GET", "HEAD"}, tutorial.Path, serve(filepath.Join(tutorial.Path, "index.html")))
	}
	for _, url := range []string{"robots.txt", "sitemap.xml", "boards/:slug"} {
		r.Match([]string{"GET", "HEAD"}, "/"+url, serve(url))
	}
	r.Static("/site-assets", filepath.Join(root, "site-assets"))
}

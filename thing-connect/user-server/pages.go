package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

func userPageEntry(staticDir, directory string) (string, error) {
	entry := filepath.Join(staticDir, directory, "index.html")
	info, err := os.Stat(entry)
	if err != nil {
		return "", fmt.Errorf("%s: %w", entry, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s: expected regular file", entry)
	}
	return entry, nil
}

func registerUserPages(r *gin.Engine, staticDir string) error {
	console, err := userPageEntry(staticDir, "console")
	if err != nil {
		return err
	}
	player, err := userPageEntry(staticDir, "player")
	if err != nil {
		return err
	}
	legacy := map[string]string{
		"/static/public-guide.html": "/getting-started",
		"/static/app/index.html":    "/devices",
		"/static/index.html":        "/", "/static/boards.html": "/boards",
		"/static/auth.html": "/login", "/static/devices.html": "/devices",
		"/static/bind.html": "/bind", "/static/player.html": "/player",
		"/static/contacts.html": "/contacts", "/static/agent.html": "/agent",
		"/static/room.html": "/room",
	}
	r.Use(func(c *gin.Context) {
		if target, ok := legacy[c.Request.URL.Path]; ok && (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) {
			if c.Request.URL.RawQuery != "" {
				target += "?" + c.Request.URL.RawQuery
			}
			c.Header("Cache-Control", "no-store")
			c.Redirect(http.StatusFound, target)
			c.Abort()
			return
		}
		c.Next()
	})
	r.Match([]string{http.MethodGet, http.MethodHead}, "/", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusFound, "/login")
	})
	r.Static("/static", staticDir)
	serve := func(entry string) gin.HandlerFunc {
		return func(c *gin.Context) {
			if c.Request.URL.Path == "/bind" {
				c.Header("Referrer-Policy", "no-referrer")
			}
			c.Header("Cache-Control", "no-cache")
			c.Header("X-Robots-Tag", "noindex, nofollow")
			c.File(entry)
		}
	}
	r.GET("/player", serve(player))
	for _, path := range []string{"/login", "/register", "/forgot-password", "/devices", "/device-sharing", "/bind", "/contacts", "/agent", "/room", "/account", "/legal", "/history", "/recognition", "/recognition-records", "/recognition-record", "/notifications"} {
		r.GET(path, serve(console))
	}
	noStoreQRHeaders := func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("X-Robots-Tag", "noindex, nofollow")
	}
	r.GET("/bind/qr/open", func(c *gin.Context) {
		noStoreQRHeaders(c)
		c.Redirect(http.StatusFound, bindQRRedirectTarget(c.Request.URL.RawQuery))
	})
	r.HEAD("/bind/qr/open", func(c *gin.Context) {
		noStoreQRHeaders(c)
		c.Header("X-ThingConnect-Bind-QR", "1")
		c.Status(http.StatusNoContent)
	})
	r.Match([]string{http.MethodGet, http.MethodHead}, "/device-share", func(c *gin.Context) {
		noStoreQRHeaders(c)
		c.File(console)
	})
	r.GET("/device-share/qr/open", func(c *gin.Context) {
		noStoreQRHeaders(c)
		// A browser inherits the original fragment when Location has none.
		c.Redirect(http.StatusFound, "/device-share")
	})
	r.HEAD("/device-share/qr/open", func(c *gin.Context) {
		noStoreQRHeaders(c)
		c.Header("X-ThingConnect-Share-QR", "1")
		c.Status(http.StatusNoContent)
	})
	// TiRTC loads these assets from fixed root paths.
	r.StaticFile("/librender.wasm", filepath.Join(staticDir, "js", "librender.wasm"))
	r.StaticFile("/plugin.wasm", filepath.Join(staticDir, "js", "plugin.wasm"))
	return nil
}

var bindCode = regexp.MustCompile(`^[0-9]{6}$`)
var bindDeviceID = regexp.MustCompile(`^[A-Za-z0-9]{12}$`)

// Match raw ASCII fields, including bare keys. A malformed code still takes precedence.
func bindQRRedirectTarget(raw string) string {
	if len(raw) > 2048 {
		return "/bind"
	}
	var code, id string
	var codes, ids int
	for _, field := range strings.Split(raw, "&") {
		key, value, _ := strings.Cut(field, "=")
		switch key {
		case "code":
			codes++
			code = value
		case "device_id":
			ids++
			id = value
		}
	}
	if codes == 1 && bindCode.MatchString(code) {
		return "/bind?code=" + code
	}
	if codes == 0 && ids == 1 && bindDeviceID.MatchString(id) {
		return "/bind?device_id=" + strings.ToUpper(id)
	}
	return "/bind"
}

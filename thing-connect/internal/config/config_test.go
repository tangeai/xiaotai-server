package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad_LogDefaults(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte("server:\n  http_port: 9003\njwt_secret: test-secret\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := Load(p)
	if cfg.Log.Level != "info" {
		t.Errorf("default Log.Level want info, got %q", cfg.Log.Level)
	}
	if cfg.Log.Format != "text" {
		t.Errorf("default Log.Format want text, got %q", cfg.Log.Format)
	}
}

func TestLoad_LogOverride(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte("server:\n  http_port: 9003\njwt_secret: test-secret\nlog:\n  level: debug\n  format: json\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := Load(p)
	if cfg.Log.Level != "debug" {
		t.Errorf("Log.Level want debug, got %q", cfg.Log.Level)
	}
	if cfg.Log.Format != "json" {
		t.Errorf("Log.Format want json, got %q", cfg.Log.Format)
	}
}

func TestLoad_InternalAndCallConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("jwt_secret: test-secret\ninternal:\n  key: shared-key\ncall:\n  server_url: http://call:9005\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := Load(p)
	if cfg.Internal.Key != "shared-key" {
		t.Errorf("Internal.Key = %q, want shared-key", cfg.Internal.Key)
	}
	if cfg.Call.ServerURL != "http://call:9005" {
		t.Errorf("Call.ServerURL = %q, want http://call:9005", cfg.Call.ServerURL)
	}
}

func TestLoad_CaptchaProvider(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	data := "jwt_secret: test-secret\ncaptcha:\n  provider: yidun\n  providers:\n    yidun:\n      captcha_id: site-id\n      secret_id: access-id\n      secret_key: access-key\n      public_config:\n        mode: popup\n"
	if err := os.WriteFile(p, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := Load(p)
	if got := cfg.Captcha.Providers["yidun"].CaptchaID; got != "site-id" {
		t.Errorf("captcha_id = %q, want site-id", got)
	}
}

func TestLoadFileRejectsUnknownField(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("jwt_secret: test-secret\nserver:\n  http_prt: 9003\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(p); err == nil {
		t.Fatal("LoadFile accepted an unknown YAML field")
	}
}

func TestLoadFileRejectsPlaceholderSecrets(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte("jwt_secret: replace-with-a-strong-random-secret\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(p); err == nil {
		t.Fatal("LoadFile accepted a public placeholder secret")
	}
}

func TestResolvePathUsesActivatedBundleOnlyWhenConfiguredFileIsMissing(t *testing.T) {
	root := t.TempDir()
	configured := filepath.Join(root, "device-server", "config.yaml")
	bundled := filepath.Join(root, "config-current", "device-server", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(bundled), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bundled, []byte("jwt_secret: bundled-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ResolvePath(configured); got != bundled {
		t.Fatalf("ResolvePath missing = %q, want %q", got, bundled)
	}
	if err := os.MkdirAll(filepath.Dir(configured), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configured, []byte("damaged: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ResolvePath(configured); got != configured {
		t.Fatalf("ResolvePath existing = %q, want %q", got, configured)
	}
	if err := os.Remove(configured); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing-target.yaml", configured); err != nil {
		t.Fatal(err)
	}
	if got := ResolvePath(configured); got != configured {
		t.Fatalf("ResolvePath broken symlink = %q, want fail-closed %q", got, configured)
	}
}

func TestWebLanguageDefaultsAndYAMLFallback(t *testing.T) {
	for _, test := range []struct {
		yaml, language string
		allow          bool
		invalid        bool
	}{
		{"", "auto", true, false},
		{"web:\n  language:\n    default: en\n    allow_switch: false\n", "en", false, false},
		{"web:\n  language:\n    default: zh-CN\n", "zh-CN", true, false},
		{"web:\n  language:\n    default: fr\n", "", false, true},
		{"web:\n  language:\n    allow_switch: maybe\n", "", false, true},
		{"web:\n  language:\n    unknown: true\n", "", false, true},
	} {
		file := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(file, []byte("jwt_secret: test-secret\n"+test.yaml), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadFile(file)
		if test.invalid {
			if err == nil {
				t.Fatal("invalid language config accepted")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Web.Language.Default != test.language || cfg.Web.Language.AllowSwitch != test.allow {
			t.Fatal(cfg.Web.Language)
		}
	}
}

func TestHTTPPortOverride(t *testing.T) {
	cfg := &Config{Server: ServerCfg{HTTPPort: 9001}}
	if err := cfg.applyHTTPPortOverride(""); err != nil || cfg.Server.HTTPPort != 9001 {
		t.Fatalf("empty override changed port: %d %v", cfg.Server.HTTPPort, err)
	}
	if err := cfg.applyHTTPPortOverride("9011"); err != nil || cfg.Server.HTTPPort != 9011 {
		t.Fatalf("override not applied: %d %v", cfg.Server.HTTPPort, err)
	}
	for _, bad := range []string{"0", "65536", "90x1", "-1"} {
		if err := cfg.applyHTTPPortOverride(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestTrustedProxyPrefix(t *testing.T) {
	for _, tc := range []struct{ proxies, reason string }{
		{"[]", ""}, {"['127.0.0.1','::1','10.0.0.0/8','2001:db8::/32']", ""},
		{"['bad-ip']", "server.trusted_proxies"}, {"['0.0.0.0/0']", "/0"},
		{"['203.0.113.4/0']", "/0"}, {"['::/0']", "/0"}, {"['2001:db8::1/0']", "/0"}, {"['::ffff:127.0.0.1/0']", "/0"},
	} {
		p := filepath.Join(t.TempDir(), "proxy.yaml")
		data := "jwt_secret: fixture-secret\nserver:\n  http_port: 9003\n  trusted_proxies: " + tc.proxies + "\n"
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadFile(p)
		if tc.reason == "" && err != nil || tc.reason != "" && (err == nil || !strings.Contains(err.Error(), tc.reason)) {
			t.Errorf("LoadFile with %s: got %v, want %q", tc.proxies, err, tc.reason)
		}
	}
}

func TestCallRoomPolicyYAML(t *testing.T) {
	for _, tc := range []struct {
		fields      string
		ring, grace int
	}{
		{"room_ttl_hours: 4", 90, 60},
		{"room_ttl_hours: 4\n  ring_ttl_seconds: 30\n  offline_grace_seconds: 0", 30, 0},
	} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte("jwt_secret: test-secret\nservice:\n  "+tc.fields+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Service.RoomTTLHours != 4 || cfg.Service.RingTTLSeconds != tc.ring || cfg.Service.OfflineGraceSeconds != tc.grace {
			t.Fatal(cfg.Service)
		}
	}
}

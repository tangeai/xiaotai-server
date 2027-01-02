package admin

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeAdminConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	content := "database:\n  dsn: test\ninternal:\n  key: 01234567890123456789012345678901\nadmin:\n  jwt_secret: 12345678901234567890123456789012\nsecurity:\n  config_encryption_key_id: test-v1\n  config_encryption_key: " + key + "\n" + body
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInternalURLValidation(t *testing.T) {
	for _, field := range []string{"user_internal_url", "device_internal_url"} {
		for _, bad := range []string{"", "relative", "https://", "ftp://host", "http://:9002", "http://host:", "http://host:65536", "http://host:0", "http://user:private@host", "https://host?q=private", "http://host?", "http://host/path#fragment", "http://host#"} {
			_, err := LoadAppConfig(writeAdminConfig(t, fmt.Sprintf("%s: %q", field, bad)))
			if err == nil || !strings.Contains(err.Error(), field) || strings.Contains(err.Error(), "private") {
				t.Errorf("%s accepted invalid URL or did not identify the field safely: %q", field, bad)
			}
		}
	}
	const custom = "https://[::1]:9443/internal/"
	cfg, err := LoadAppConfig(writeAdminConfig(t, "device_internal_url: "+custom+"\nuser_internal_url: "+custom))
	if err != nil || cfg.UserInternalURL != custom || cfg.DeviceInternalURL != custom {
		t.Fatalf("custom URLs not preserved: %v", err)
	}
}

func TestUserInternalURL(t *testing.T) {
	for body, want := range map[string]string{
		"": "http://127.0.0.1:9002",
		"user_internal_url: http://user-server:9002":     "http://user-server:9002",
		"user_internal_url: https://custom.example.test": "https://custom.example.test",
	} {
		cfg, err := LoadAppConfig(writeAdminConfig(t, body))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.UserInternalURL != want {
			t.Errorf("user_internal_url = %q, want %q", cfg.UserInternalURL, want)
		}
	}
	if _, err := LoadAppConfig(writeAdminConfig(t, "user_internal_urll: invalid")); err == nil {
		t.Fatal("accepted unknown field")
	}
}

func TestLoadAppConfigRejectsUnknownField(t *testing.T) {
	_, err := LoadAppConfig(writeAdminConfig(t, "server:\n  http_prt: 9000\n"))
	if err == nil || !strings.Contains(err.Error(), "http_prt") {
		t.Fatalf("expected unknown-field error, got %v", err)
	}
}

func TestLoadAppConfigRejectsPlaceholderSecret(t *testing.T) {
	path := writeAdminConfig(t, "")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "12345678901234567890123456789012", "replace-with-a-separate-admin-jwt-secret-at-least-32-characters", 1))
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAppConfig(path); err == nil {
		t.Fatal("LoadAppConfig accepted a public placeholder secret")
	}
}

func TestLoadAppConfigDatabasePool(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		path := writeAdminConfig(t, "")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		fields := "  max_open_conns: 10\n  max_idle_conns: 2\n"
		if invalid {
			fields = "  max_open_conns: 1\n  max_idle_conns: 2\n"
		}
		raw = []byte(strings.Replace(string(raw), "database:\n", "database:\n"+fields, 1))
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadAppConfig(path)
		if invalid {
			if err == nil {
				t.Fatal("invalid pool accepted")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		open, idle, err := cfg.Database.ConnectionLimits()
		if err != nil || open != 10 || idle != 2 {
			t.Fatalf("pool = %d/%d, %v", open, idle, err)
		}
	}
}

func TestAdminTrustedProxies(t *testing.T) {
	for _, v := range []string{"::/0", "192.0.2.1/0", "bad", ""} {
		if _, err := LoadAppConfig(writeAdminConfig(t, "server:\n  trusted_proxies: ['"+v+"']\n")); err == nil {
			t.Errorf("accepted %s", v)
		}
	}
	if _, err := LoadAppConfig(writeAdminConfig(t, "server:\n  trusted_proxies: ['::1','10.0.0.0/8']\n")); err != nil {
		t.Fatal(err)
	}
}

func TestGeoDirectoryConfig(t *testing.T) {
	for _, dir := range []string{"", "maps", "/opt/maps"} {
		cfg, err := LoadAppConfig(writeAdminConfig(t, "geo:\n  directory: \""+dir+"\"\n"))
		if err != nil || cfg.Geo.Directory != dir {
			t.Fatalf("geo.directory %q: %v", dir, err)
		}
	}
	if _, err := LoadAppConfig(writeAdminConfig(t, "geo:\n  location: maps\n")); err == nil {
		t.Fatal("unexpected geo field accepted")
	}
}

func TestExternalDataConfig(t *testing.T) {
	cfg, err := LoadAppConfig(writeAdminConfig(t, "external_data: {directory: /data/external}\nip_location: {directory: /data/ipdb}\n"))
	if err != nil || cfg.ExternalData.Directory != "/data/external" || cfg.IPLocation.Directory != "/data/ipdb" {
		t.Fatal(err)
	}
	if _, err := LoadAppConfig(writeAdminConfig(t, "external_data: {unknown: true}")); err == nil {
		t.Fatal("unknown field accepted")
	}
}

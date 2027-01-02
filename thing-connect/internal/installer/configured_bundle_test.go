package installer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"thing-connect/internal/admin"
	baseconfig "thing-connect/internal/config"
)

func TestDatabaseTargetIdentityIgnoresCredentialsButNotTarget(t *testing.T) {
	first, err := databaseTargetIdentity("migration:secret@tcp(db.internal:3306)/thing_connect?parseTime=true")
	if err != nil {
		t.Fatal(err)
	}
	second, err := databaseTargetIdentity("runtime:other@tcp(db.internal:3306)/thing_connect?charset=utf8mb4")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("same target identities differ: %q != %q", first, second)
	}
	different, err := databaseTargetIdentity("runtime:other@tcp(db.internal:3306)/other_database")
	if err != nil {
		t.Fatal(err)
	}
	if different == first {
		t.Fatal("different database names produced the same identity")
	}
}

func TestValidateConfiguredServiceBundleRejectsInvalidInternalURL(t *testing.T) {
	options := testOptions(t)
	if _, err := NewFileBundleStore(options).Publish(context.Background(), testDraft(), "operation-1"); err != nil {
		t.Fatal(err)
	}
	path := baseconfig.ResolvePath(filepath.Join(options.DeployRoot, "admin-server", "config.yaml"))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"user_internal_url", "device_internal_url"} {
		body := string(raw) + "\n" + field + ": \"http://host#\"\n"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if err := ValidateConfiguredServiceBundle(options.DeployRoot); err == nil || !strings.Contains(err.Error(), field) {
			t.Fatalf("expected %s validation error, got %v", field, err)
		}
	}
}

func TestValidateConfiguredServiceBundleAcceptsRequiredOnlyRevision(t *testing.T) {
	options := testOptions(t)
	if _, err := NewFileBundleStore(options).Publish(context.Background(), testDraft(), "operation-1"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConfiguredServiceBundle(options.DeployRoot); err != nil {
		t.Fatalf("required-only bundle: %v", err)
	}
}

func TestRedisAndWriteLimitsInConfiguredBundle(t *testing.T) {
	root := t.TempDir()
	// Use the shipped examples so a stale service template fails the same
	// strict validation as the -validate-config-bundle command.
	for _, service := range serviceCatalog {
		t.Run(service.Name, func(t *testing.T) {
			dir := filepath.Join("..", "..", service.Name)
			if !service.Business {
				dir = filepath.Join("..", "..", "admin", service.Name)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "config.yaml.example"))
			if err != nil {
				t.Fatal(err)
			}
			body := strings.ReplaceAll(string(raw), "replace-with-base64-32-byte-random-key", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
			body = strings.ReplaceAll(body, "replace-with-", "fixture-")
			file := filepath.Join(root, service.Name, "config.yaml")
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			write := func(text string) {
				t.Helper()
				if err := os.WriteFile(file, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(text, addr string, pool, idle int) {
				t.Helper()
				write(text)
				var redis baseconfig.RedisCfg
				var db baseconfig.DatabaseCfg
				if service.Business {
					cfg, err := baseconfig.LoadFile(file)
					if err != nil {
						t.Fatal(err)
					}
					redis, db = cfg.Redis, cfg.Database
					limits, err := cfg.Server.RequestLimits.Resolve()
					if err != nil || limits.Write.Concurrency != 128 || limits.Write.Timeout != 10*time.Second {
						t.Fatalf("write=%v, err=%v", limits.Write, err)
					}
				} else {
					cfg, err := admin.LoadAppConfig(file)
					if err != nil {
						t.Fatal(err)
					}
					redis, db = cfg.Redis, cfg.Database
				}
				if redis.Addr != addr || redis.PoolSize != pool || redis.MinIdleConns != idle {
					t.Fatal("unexpected Redis defaults")
				}
				opened, kept, err := db.ConnectionLimits()
				wantOpen, wantIdle := 15, 5
				switch service.Name {
				case "user-server", "call-server", "device-server":
					wantOpen, wantIdle = 25, 8
				}
				if err != nil || opened != wantOpen || kept != wantIdle {
					t.Fatalf("database pool %d/%d, err=%v", opened, kept, err)
				}
			}
			const local = "  addr: \"127.0.0.1:6379\""
			legacy := strings.Replace(body, "    write: {concurrency: 128, timeout: 10s}\n", "", 1)
			check(legacy, "127.0.0.1:6379", max(64, 10*runtime.GOMAXPROCS(0)), 8)
			check(strings.Replace(legacy, local, "", 1), "127.0.0.1:6379", max(64, 10*runtime.GOMAXPROCS(0)), 8)
			const sentinel = `  master_name: primary
  sentinel_addrs: ["sentinel-1:26379", "[::1]:26379"]
  sentinel_password: sentinel-secret
  pool_size: 12
  min_idle_conns: 3`
			current := strings.Replace(body, local, sentinel, 1)
			if service.Business {
				current = strings.Replace(current, `"sentinel-1:26379", "[::1]:26379"`, `"[::1]:26379", "sentinel-1:26379"`, 1)
				current = strings.Replace(current, "pool_size: 12", "pool_size: 13", 1)
				check(current, "", 13, 3)
			} else {
				check(current, "", 12, 3)
			}
		})
	}
	if err := ValidateConfiguredServiceBundle(root); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "user-server", "config.yaml")
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{"master_name: primary", "master_name: other"},
		{"[::1]:26379", "other:26379"},
		{"sentinel-secret", "other-sentinel-secret"},
		{"\n  password: \"\"", "\n  password: other-data-secret"},
		{"db: 0", "db: 1"},
		{"db: 0", "db: -1"},
		{"write: {concurrency: 128", "write: {concurrency: -1"},
		{"write: {concurrency: 128", "write: {concurrenc: 128"},
	} {
		changed := strings.Replace(string(original), change[0], change[1], 1)
		if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
			t.Fatal(err)
		}
		err := ValidateConfiguredServiceBundle(root)
		if err == nil || !strings.Contains(err.Error(), "user-server") || strings.Contains(err.Error(), "secret") {
			t.Errorf("bundle accepted invalid %s or leaked credentials", strings.Split(change[0], ":")[0])
		}
	}
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	for _, service := range serviceCatalog {
		file := filepath.Join(root, service.Name, "config.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"pool_siz: 1", "addr: host:6379", "unrecognized: []"} {
			text := strings.Replace(string(raw), "redis:\n", "redis:\n  "+field+"\n", 1)
			if err := os.WriteFile(file, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			err := ValidateConfiguredServiceBundle(root)
			if err == nil || !strings.Contains(err.Error(), service.Name) || strings.Contains(err.Error(), "sentinel-secret") {
				t.Fatalf("%s: accepted bad Redis config or exposed password", service.Name)
			}
		}
		if err := os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

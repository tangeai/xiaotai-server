package config

import (
	"runtime"
	"strings"
	"testing"
)

func TestRedisValidate(t *testing.T) {
	for _, cfg := range []RedisCfg{
		{}, {Addr: "redis:6379", DB: 1, PoolSize: 4, MinIdleConns: 4},
		{Password: "data-secret", DB: 0},
		{MasterName: "primary", SentinelAddrs: []string{"a:1"}, DB: 1, Password: "data-secret", SentinelPassword: "sentinel-secret"},
		{MasterName: "primary", SentinelAddrs: []string{"sentinel-1.local:26379", "127.0.0.1:1", "[::1]:65535"}},
	} {
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	invalid := []RedisCfg{
		{DB: -1}, {DB: -1, MasterName: "primary", SentinelAddrs: []string{"a:1"}},
		{SentinelPassword: "sentinel-secret"}, {Addr: "local:6379", SentinelPassword: " "},
		{MasterName: "primary"}, {SentinelAddrs: []string{"a:1"}},
		{MasterName: " ", SentinelAddrs: []string{"a:1"}},
		{Addr: "local:6379", MasterName: "primary", SentinelAddrs: []string{"a:1"}},
		{PoolSize: -1}, {MinIdleConns: -1}, {PoolSize: 2, MinIdleConns: 3},
	}
	for _, addr := range []string{"", "host", "host:", ":1", "a:0", "a:65536", "a:-1", "a:x", "a: 1", "bad host:1", "foo..bar:1", "999.0.0.1:1", "::1:123", "[bad]:1", "redis://host:26379", "data-secret:sentinel-secret@host:1"} {
		invalid = append(invalid, RedisCfg{MasterName: "primary", SentinelAddrs: []string{"a:1", addr}})
	}
	for i, cfg := range invalid {
		cfg.Password = "data-secret"
		if cfg.MasterName != "" {
			cfg.SentinelPassword = "sentinel-secret"
		}
		err := cfg.Validate()
		if err == nil || strings.Contains(err.Error(), cfg.Password) || strings.Contains(err.Error(), "sentinel-secret") {
			t.Errorf("invalid Redis case %d accepted or leaked credentials", i)
		}
	}
}

func TestRedisDefaults(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	for _, tc := range []struct{ cpus, pool, idle, wantPool, wantIdle int }{
		{2, 0, 0, 64, 8}, {12, 0, 0, 120, 8}, {2, 3, 0, 3, 3}, {2, 12, 4, 12, 4},
	} {
		runtime.GOMAXPROCS(tc.cpus)
		cfg := RedisCfg{PoolSize: tc.pool, MinIdleConns: tc.idle}.WithDefaults()
		if cfg.Addr != "127.0.0.1:6379" || cfg.PoolSize != tc.wantPool || cfg.MinIdleConns != tc.wantIdle {
			t.Errorf("cpus=%d: addr=%q pool=%d idle=%d", tc.cpus, cfg.Addr, cfg.PoolSize, cfg.MinIdleConns)
		}
	}
}

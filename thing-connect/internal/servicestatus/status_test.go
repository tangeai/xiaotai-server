package servicestatus

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"thing-connect/internal/testenv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type testPinger struct{ err error }

func (p testPinger) PingContext(context.Context) error { return p.err }

func TestRegisterHealthReportsDependencyState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterHealth(router, map[string]DependencyProbe{
		"database": func(context.Context) error { return nil },
		"redis":    func(context.Context) error { return errors.New("offline") },
	})

	live := httptest.NewRecorder()
	router.ServeHTTP(live, httptest.NewRequest(http.MethodGet, "/health/live", nil))
	if live.Code != http.StatusOK || !strings.Contains(live.Body.String(), `"live"`) {
		t.Fatalf("unexpected liveness response: %d %s", live.Code, live.Body.String())
	}
	ready := httptest.NewRecorder()
	router.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if ready.Code != http.StatusServiceUnavailable || !strings.Contains(ready.Body.String(), `"redis"`) {
		t.Fatalf("unexpected readiness response: %d %s", ready.Code, ready.Body.String())
	}
}

func TestReporterIdentityAndValidation(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	defer client.Close()
	if _, err := NewReporter(nil, "device-server", nil, nil); err == nil {
		t.Fatal("nil Redis client accepted")
	}
	if _, err := NewReporter(client, "unknown", nil, nil); err == nil {
		t.Fatal("unknown service accepted")
	}
	t.Setenv("SERVICE_INSTANCE_ID", "invalid instance")
	if _, err := NewReporter(client, "device-server", nil, nil); err == nil {
		t.Fatal("unsafe instance ID accepted")
	}
	t.Setenv("SERVICE_INSTANCE_ID", "node-a-1")
	t.Setenv("SERVICE_NODE_NAME", " node-a ")
	t.Setenv("SERVICE_ZONE", "zone-1")
	t.Setenv("BUILD_VERSION", "v-test")
	reporter, err := NewReporter(client, "device-server", nil, func() map[string]int64 { return map[string]int64{"device.code_policy": 3} })
	if err != nil {
		t.Fatal(err)
	}
	if reporter.instance.InstanceID != "node-a-1" || reporter.instance.Node != "node-a" || reporter.instance.Zone != "zone-1" || reporter.instance.Version != "v-test" {
		t.Fatalf("environment identity not applied: %+v", reporter.instance)
	}
	if reporter.key != heartbeatKey("device-server", "node-a-1") {
		t.Fatalf("unexpected heartbeat key: %q", reporter.key)
	}
}

func TestServiceStatusHelpers(t *testing.T) {
	if !allHealthy(nil) || !allHealthy(map[string]string{"db": "healthy", "redis": "healthy"}) || allHealthy(map[string]string{"db": "unhealthy"}) {
		t.Fatal("dependency health aggregation returned an unexpected result")
	}
	if !contains(ExpectedServices, "call-server") || contains(ExpectedServices, "admin-server") {
		t.Fatal("expected service membership returned an unexpected result")
	}
	if firstNonEmpty(" ", " node ", "fallback") != "node" || firstNonEmpty("", " ") != "" {
		t.Fatal("firstNonEmpty returned an unexpected result")
	}
	if err := SQLProbe(testPinger{})(context.Background()); err != nil {
		t.Fatalf("healthy SQL probe failed: %v", err)
	}
	want := errors.New("db down")
	if err := SQLProbe(testPinger{err: want})(context.Background()); !errors.Is(err, want) {
		t.Fatalf("SQL probe did not preserve the dependency error: %v", err)
	}
}

func TestOfflineServiceSummarySerializesInstancesAsArray(t *testing.T) {
	summaries := summarizeServices(nil)
	if len(summaries) != len(ExpectedServices) {
		t.Fatalf("summary count = %d", len(summaries))
	}
	payload, err := json.Marshal(summaries[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), `"instances":null`) || !strings.Contains(string(payload), `"instances":[]`) {
		t.Fatalf("offline service response must use an empty array: %s", payload)
	}
}

func TestReporterPublishesMetricsThroughAggregator(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = client.Close() })
	t.Setenv("SERVICE_INSTANCE_ID", "presence-metrics-integration-test")
	probes := map[string]DependencyProbe{
		"presence":             func(context.Context) error { return nil },
		"presence_connections": func(context.Context) error { return errors.New("backlog overdue") },
	}
	router := gin.New()
	RegisterHealth(router, probes)
	ready := httptest.NewRecorder()
	router.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if ready.Code != http.StatusServiceUnavailable || !strings.Contains(ready.Body.String(), `"failed_dependencies":["presence_connections"]`) {
		t.Fatalf("unexpected readiness: %d %s", ready.Code, ready.Body.String())
	}
	reporter, err := NewReporter(client, "device-server", probes, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Cleanup(func() { client.Del(ctx, reporter.key); client.SRem(ctx, instanceIndex, reporter.key) })
	measured := time.Now().UnixMilli()
	reporter.SetMetrics(func() map[string]int64 {
		return map[string]int64{"connection_pending": 42, "connection_oldest_pending_age_ms": 151000, "connection_backlog_measured_at_ms": measured}
	})
	reporter.report(ctx)
	summaries, err := NewAggregator(client).List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, summary := range summaries {
		for _, instance := range summary.Instances {
			if instance.InstanceID == "presence-metrics-integration-test" {
				if instance.Metrics["connection_pending"] != 42 || instance.Metrics["connection_oldest_pending_age_ms"] != 151000 ||
					instance.Metrics["connection_backlog_measured_at_ms"] != measured || instance.Dependencies["presence"] != "healthy" || instance.Dependencies["presence_connections"] != "unhealthy" {
					t.Fatalf("metrics or readiness lost: %+v", instance)
				}
				return
			}
		}
	}
	t.Fatal("reported instance missing")
}

func TestReporterDetectsLiveDuplicateInstanceID(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = client.Close() })
	t.Setenv("SERVICE_INSTANCE_ID", "duplicate-id-integration-test")
	newReporter := func() *Reporter {
		reporter, err := NewReporter(client, "device-server", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return reporter
	}
	ctx := context.Background()
	previous := newReporter()
	t.Cleanup(func() { client.Del(ctx, previous.key); client.SRem(ctx, instanceIndex, previous.key) })
	previous.report(ctx)

	// A restarted process starts after its predecessor's last heartbeat.
	time.Sleep(5 * time.Millisecond)
	restarted := newReporter()
	if restarted.instanceIDShared(ctx) {
		t.Fatal("previous generation of the same instance reported as duplicate")
	}
	restarted.report(ctx)

	// The predecessor is still alive and reports again: both sides see it.
	if !previous.instanceIDShared(ctx) {
		t.Fatal("older live process did not detect the newer process")
	}
	previous.report(ctx)
	if !restarted.instanceIDShared(ctx) {
		t.Fatal("newer process did not detect the older live process")
	}
	payload, err := client.Get(ctx, previous.key).Bytes()
	if err != nil || !strings.Contains(string(payload), `"instance_id":"unhealthy"`) {
		t.Fatalf("conflict not published as unhealthy dependency: %v %s", err, payload)
	}
}

func TestOTAFamilyRequiresEveryLiveInstance(t *testing.T) {
	ready := Instance{Capabilities: []string{OTAFirmwareFamily}}
	duplicate := ready
	duplicate.Dependencies = map[string]string{DependencyInstanceID: "unhealthy"}
	for _, tc := range []struct {
		fleet []Instance
		want  bool
	}{
		{nil, false}, {[]Instance{ready, {}}, false}, {[]Instance{ready, duplicate}, false}, {[]Instance{ready, ready}, true},
	} {
		if got := allSupportOTAFamily(tc.fleet); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}

func TestOTAFamilyUnreadableHeartbeatBlocksUntilRecovery(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	defer client.Close()
	ctx := context.Background()
	aggregator := NewAggregator(client)
	keys := []string{heartbeatKey("device-server", "ota-ready"), heartbeatKey("device-server", "ota-recovering")}
	defer client.Del(ctx, keys...)
	defer client.SRem(ctx, instanceIndex, keys)
	report := func(key, payload string) {
		t.Helper()
		if err := client.Set(ctx, key, payload, heartbeatTTL).Err(); err != nil {
			t.Fatal(err)
		}
	}
	ready := `{"service":"device-server","instance_id":"ota-ready","capabilities":["ota.firmware_family"]}`
	report(keys[0], ready)
	if err := client.SAdd(ctx, instanceIndex, keys).Err(); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{"{", "{}", ready} {
		report(keys[1], payload)
		if _, err := aggregator.List(ctx); err != nil {
			t.Fatal(err)
		}
		if allowed, err := aggregator.DeviceServersSupportOTAFamily(ctx); err != nil || allowed {
			t.Fatalf("unconfirmed heartbeat %q: allowed=%t err=%v", payload, allowed, err)
		}
	}
	report(keys[1], strings.Replace(ready, "ota-ready", "ota-recovering", 1))
	if allowed, err := aggregator.DeviceServersSupportOTAFamily(ctx); err != nil || !allowed {
		t.Fatalf("repaired heartbeat: allowed=%t err=%v", allowed, err)
	}
}

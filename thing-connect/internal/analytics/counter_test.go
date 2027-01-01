package analytics

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"thing-connect/internal/tz"
)

type writeFunc func(context.Context, FlushBatch) error

func (f writeFunc) ApplyBatch(ctx context.Context, b FlushBatch) error { return f(ctx, b) }

type hllFunc func(context.Context, map[string][]string) error

func (f hllFunc) AddMembers(ctx context.Context, b map[string][]string) error { return f(ctx, b) }

func TestConcurrentUsageRetryShutdown(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var attempts []FlushBatch
	var members map[string][]string
	c := New("user-server", writeFunc(func(_ context.Context, b FlushBatch) error {
		b.Rows = slices.Clone(b.Rows)
		b.DeviceRows = slices.Clone(b.DeviceRows)
		attempts = append(attempts, b)
		if len(attempts) == 1 {
			close(started)
			<-release
			return context.DeadlineExceeded
		}
		return nil
	}), hllFunc(func(_ context.Context, b map[string][]string) error { members = b; return nil }))
	c.RecordUserLogin(7)
	c.Record(DeviceWatch, "7", Dim{"role", "owner"})
	c.Record(DeviceWatch, "7", Dim{"role", "guest"})
	c.oldest = time.Now().Add(-2 * time.Minute)
	go func() {
		<-started
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); c.Record(DeviceShareClaim, "8") }()
		}
		wg.Wait()
		close(release)
	}()
	ctx, cancel := context.WithCancel(context.Background())
	if c.flush(ctx) || c.Health(ctx) == nil {
		t.Fatal("uncertain commit lost")
	}
	if m := c.Metrics(); len(m) != 8 || m["analytics_pending"] != 52 || m["analytics_oldest_pending_age_ms"] < 120000 || m["analytics_flush_failures_total"] != 1 || m["analytics_hll_pending"] != 2 {
		t.Fatal(m)
	}
	cancel()
	c.Run(ctx)
	if len(attempts) != 3 || !reflect.DeepEqual(attempts[0], attempts[1]) || attempts[2].BatchID == attempts[0].BatchID || !regexp.MustCompile("^[0-9a-f]{32}$").MatchString(attempts[0].BatchID) {
		t.Fatal(attempts)
	}
	rows := attempts[0].Rows
	if len(attempts[0].DeviceRows) != 1 || attempts[0].DeviceRows[0].Count != 2 || attempts[2].DeviceRows[0].Count != 50 || len(rows) != 3 || rows[0].Count != 2 || rows[1].DimVal != "guest" || rows[2].DimVal != "owner" || attempts[2].Rows[0].Count != 50 {
		t.Fatal(attempts)
	}
	if m := c.Metrics(); m["analytics_pending"] != 0 || m["analytics_hll_pending"] != 0 || c.Health(ctx) != nil || len(members) != 2 {
		t.Fatal(m)
	}
}

func TestRegistryAndValidation(t *testing.T) {
	r := Registry()
	if len(r) != 7 {
		t.Fatal(r)
	}
	r[1].Dims[0].Options[0].Value = "arbitrary"
	if valid(VoIPCall, []Dim{{"direction", "arbitrary"}}) {
		t.Fatal("registry leaked")
	}
	c := New("test", writeFunc(func(context.Context, FlushBatch) error { return nil }), hllFunc(func(context.Context, map[string][]string) error { return errors.New("offline") }))
	c.Record("unknown", "1")
	c.Record(DeviceWatch, "1", Dim{"role", "invalid"})
	c.Record(DeviceWatch, "1", Dim{"role", "guest"}, Dim{"role", "guest"})
	c.Record(AIRecognition, "1")
	c.Record(AITalk, "")
	c.RecordActiveDevice("tmp_1")
	c.RecordActiveDevice("device")
	c.RecordUserLogin(1)
	c.RecordActiveUser(1)
	if c.hll.flush(context.Background()) || c.Health(context.Background()) != nil {
		t.Fatal("Redis error affected health")
	}
	if m := c.Metrics(); m["analytics_dropped_total"] != 4 || m["analytics_pending"] != 1 || m["analytics_hll_pending"] != 3 || m["analytics_hll_failures_total"] != 1 {
		t.Fatal(m)
	}
}

func TestHLLDayAndCapacity(t *testing.T) {
	h := newHLL(nil)
	midnight := time.Date(2030, 3, 1, 0, 0, 0, 0, tz.Beijing).UTC()
	h.add(midnight.Add(-time.Second), "x", "dau:user")
	h.add(midnight, "x", "dau:user")
	if h.size != 2 || len(h.seenToday) != 1 || len(h.pending["dau:user:2030-02-28"]) != 1 {
		t.Fatal(h.size)
	}
	for i := 0; i < maxMembers; i++ {
		h.add(midnight, strconv.Itoa(i), "dau:user")
	}
	if h.dropped != 1 || len(h.pending["dau:user:2030-03-01"]) != maxMembers {
		t.Fatal(h.dropped)
	}
	h.add(midnight.AddDate(0, 0, 2), "z", "dau:device")
	if h.dropped != 2 || h.size != maxMembers+1 {
		t.Fatal(h.size, h.dropped)
	}
	for i := 0; i < maxSeen; i++ {
		if i%maxMembers == 0 {
			clear(h.pending)
			h.size = 0
		}
		h.add(midnight.AddDate(0, 0, 2), strconv.Itoa(i), "dau:user")
	}
	if len(h.seenToday) != maxSeen {
		t.Fatal(len(h.seenToday))
	}
}

func TestHLLSnapshotAndTimeout(t *testing.T) {
	var h *hllBuffer
	h = newHLL(hllFunc(func(ctx context.Context, b map[string][]string) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second || len(b) != 1 {
			t.Fatal("invalid pipeline")
		}
		h.add(time.Now(), "new", "dau:user")
		return nil
	}))
	h.add(time.Now(), "old", "dau:user")
	if !h.flush(context.Background()) || h.size != 1 {
		t.Fatal("new member lost")
	}
}

func TestHLLThresholdBackoffAndShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan time.Time, 3)
	attempts := 0
	h := newHLL(hllFunc(func(_ context.Context, b map[string][]string) error {
		attempts++
		started <- time.Now()
		if attempts == 1 {
			return errors.New("redis offline")
		}
		return nil
	}))
	done := make(chan struct{})
	go func() { defer close(done); h.run(ctx) }()
	for i := 0; i < 256; i++ {
		h.add(time.Now(), strconv.Itoa(i), "dau:user")
	}
	next := func() time.Time {
		t.Helper()
		select {
		case at := <-started:
			return at
		case <-time.After(3 * time.Second):
			t.Fatal("HLL worker stalled")
			return time.Time{}
		}
	}
	first := next()
	for i := 256; i < 512; i++ {
		h.add(time.Now(), strconv.Itoa(i), "dau:user")
	}
	if delay := next().Sub(first); delay < time.Second {
		t.Fatal("threshold bypassed retry delay", delay)
	}
	h.add(time.Now(), "final", "dau:user")
	cancel()
	<-done
	if h.size != 0 || h.failures != 1 || attempts != 3 {
		t.Fatal(h.size, h.failures, attempts)
	}
}

func TestCountersRemainUnhealthyWhenReplayLeavesOverdueEvents(t *testing.T) {
	ctx := context.Background()
	c := New("test", writeFunc(func(context.Context, FlushBatch) error { return nil }), hllFunc(func(context.Context, map[string][]string) error { return nil }))
	c.Record(AITalk, "")
	c.oldest = time.Now().Add(-3 * time.Minute)
	if _, err := c.freeze(); err != nil {
		t.Fatal(err)
	}
	c.Record(DeviceCall, "", Dim{"call_type", "audio"})
	c.oldest = time.Now().Add(-2 * time.Minute)
	if !c.flush(ctx) || c.Health(ctx) == nil || c.Metrics()["analytics_pending"] != 1 {
		t.Fatal(c.Metrics())
	}
	if !c.flush(ctx) || c.Health(ctx) != nil {
		t.Fatal(c.Metrics())
	}
}

func TestDeviceCapacityAndValidation(t *testing.T) {
	c := New("test", writeFunc(func(context.Context, FlushBatch) error { return nil }), hllFunc(func(context.Context, map[string][]string) error { t.Error("unexpected HLL"); return nil }))
	for _, m := range Registry() {
		if m.SubjectType != "device" || (m.Key == AIRecognition) != (m.Source == "rollup_sql") {
			t.Fatal(m)
		}
	}
	for _, id := range []string{"tmp_x", strings.Repeat("台", 22)} {
		c.Record(DeviceCall, id)
		c.RecordDeviceOnly(DeviceCall, id)
	}
	c.RecordDeviceOnly(DeviceCall, "")
	c.RecordDeviceOnly("unknown", "x")
	if c.dropped != 6 || c.events != 0 {
		t.Fatal(c.Metrics())
	}
	c.Record(MultiIntercom, "")
	if len(c.devicePending) != 0 || len(c.pending) != 1 {
		t.Fatal(c.Metrics())
	}
	for i := 0; i < maxDeviceRows; i++ {
		c.RecordDeviceOnly(DeviceCall, strconv.Itoa(i))
		if i == 98 || i == 499 {
			select {
			case <-c.wake:
			default:
				t.Fatal("missing wake", i)
			}
		}
	}
	c.Record(DeviceWatch, "excess", Dim{"role", "guest"})
	c.RecordDeviceOnly(DeviceCall, "0")
	if c.dropped != 7 || len(c.pending) != 1 || len(c.devicePending) != maxDeviceRows || c.hll.size != 0 {
		t.Fatal(c.Metrics())
	}
	clear(c.devicePending)
	for i := 1; i < maxRows; i++ {
		c.pending[Key{Feature: strconv.Itoa(i)}] = 1
	}
	c.Record(AITalk, "new")
	if len(c.devicePending) != 0 || c.dropped != 8 {
		t.Fatal("partial admission")
	}
}

func TestDeviceOnlySorted(t *testing.T) {
	var got FlushBatch
	c := New("test", writeFunc(func(ctx context.Context, b FlushBatch) error {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) < 4*time.Second {
			t.Fatal("short deadline")
		}
		got = b
		return nil
	}), hllFunc(func(context.Context, map[string][]string) error { t.Error("unexpected HLL"); return nil }))
	for _, id := range []string{"设备", "a", "Z", "a"} {
		c.RecordDeviceOnly(DeviceCall, id)
	}
	if !c.flush(context.Background()) || len(got.Rows) != 0 || len(got.DeviceRows) != 3 || got.DeviceRows[0].DeviceID != "Z" || got.DeviceRows[1].Count != 2 || got.DeviceRows[2].DeviceID != "设备" || c.hll.size != 0 {
		t.Fatal(got)
	}
}

func TestHLLConcurrentWakeShutdown(t *testing.T) {
	h := newHLL(hllFunc(func(context.Context, map[string][]string) error { return nil }))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); h.run(ctx) }()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 1024; j++ {
				h.add(time.Now(), strconv.Itoa(n*1024+j), "dau:user")
			}
		}(i)
	}
	wg.Wait()
	cancel()
	select {
	case <-done:
		if h.size != 0 {
			t.Fatal(h.size)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown blocked")
	}
}

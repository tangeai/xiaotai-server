package devicewatch

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"thing-connect/internal/queuehealth"
)

type queueStub struct {
	RevokeQueue
	pending RevokeBacklog
	claimed atomic.Bool
}

func (q *queueStub) Backlog(context.Context) (RevokeBacklog, error) { return q.pending, nil }
func (q *queueStub) Claim(_ context.Context, limit int, _ time.Duration) ([]PendingRevoke, error) {
	if q.claimed.Swap(true) {
		return nil, nil
	}
	return make([]PendingRevoke, limit), nil
}
func (q *queueStub) Current(context.Context, PendingRevoke) (bool, error) { return true, nil }
func (q *queueStub) Finish(ctx context.Context, _ PendingRevoke, _ bool, _ time.Duration) (bool, error) {
	return true, ctx.Err()
}

type publisherFunc func(context.Context, RevokeEvent, time.Duration) (bool, error)

func (f publisherFunc) PublishWatchRevoke(ctx context.Context, e RevokeEvent, t time.Duration) (bool, error) {
	return f(ctx, e, t)
}

func TestRevokeWorkersAndShutdown(t *testing.T) {
	for i, want := range []time.Duration{2 * time.Second, 4 * time.Second, 6 * time.Second, 6 * time.Second} {
		if d := retryDelay(i + 1); d < want*9/10 || d > want*11/10 {
			t.Fatal(d)
		}
	}
	started := make(chan time.Duration, 33)
	d := NewRevokeDispatcher(&queueStub{}, publisherFunc(func(ctx context.Context, _ RevokeEvent, timeout time.Duration) (bool, error) {
		started <- timeout
		<-ctx.Done()
		return false, ctx.Err()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	for i := 0; i < 32; i++ {
		select {
		case timeout := <-started:
			if timeout != 2*time.Second {
				t.Fatal(timeout)
			}
		case <-time.After(time.Second):
			t.Fatal("offline device blocked another device")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("failed to drain")
	}
	if d.Metrics()["watch_revoke_retry_total"] != 32 || d.Metrics()["watch_revoke_publish_failed_total"] != 0 {
		t.Fatal(d.Metrics())
	}
}

func TestRevokeTransportHealthAndBacklog(t *testing.T) {
	ctx := context.Background()
	var transport error
	q := &queueStub{}
	d := NewRevokeDispatcher(q, publisherFunc(func(context.Context, RevokeEvent, time.Duration) (bool, error) { return false, transport }))
	if d.Health(ctx) == nil {
		t.Fatal("no sample")
	}
	sample := func() {
		c, cancel := context.WithCancel(ctx)
		cancel()
		d.monitor.Run(c)
	}
	q.pending.Expired = 8
	sample()
	for i := 0; i < 4; i++ {
		d.deliver(ctx, PendingRevoke{})
	}
	if d.Health(ctx) != nil {
		t.Fatal("offline ACK timeout or natural expiry degraded service")
	}
	transport = errors.New("broker offline")
	for i := 0; i < 3; i++ {
		d.deliver(ctx, PendingRevoke{})
		if (d.Health(ctx) != nil) != (i == 2) {
			t.Fatal("failure threshold", i)
		}
	}
	transport = nil
	d.deliver(ctx, PendingRevoke{})
	if d.Health(ctx) != nil {
		t.Fatal("broker did not recover")
	}
	q.pending.Backlog = queuehealth.Backlog{Pending: 1, OldestAge: 241 * time.Second}
	sample()
	d.deliver(ctx, PendingRevoke{})
	if d.Health(ctx) == nil {
		t.Fatal("successful write masked stuck backlog")
	}
	q.pending.Backlog = queuehealth.Backlog{}
	sample()
	if d.Health(ctx) != nil {
		t.Fatal("backlog did not recover")
	}
	now := time.Now()
	for i := 0; i < 3; i++ {
		d.redisErrors.record(now, errors.New("redis"))
	}
	if d.Health(ctx) == nil || d.redisErrors.degraded(now.Add(5*time.Minute+time.Second)) {
		t.Fatal("redis error window")
	}
	sample()
	if d.Health(ctx) != nil {
		t.Fatal("redis did not recover")
	}
}

type batchFunc func(context.Context, []RevokeEvent) error

func (f batchFunc) EnqueueBatch(ctx context.Context, b []RevokeEvent) error { return f(ctx, b) }
func TestRevokeBatchAndCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ids []string
	for i := 0; i < 401; i++ {
		ids = append(ids, fmt.Sprint(i))
	}
	at := time.Now()
	calls, count := 0, 0
	RevokeAfterCommit(ctx, batchFunc(func(ctx context.Context, b []RevokeEvent) error {
		calls++
		if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || len(b) > 200 {
			t.Fatal("batch limit or context")
		}
		for i, e := range b {
			if e.DeviceID != ids[count+i] || e.RevokedAt != at.Unix() {
				t.Fatal(e)
			}
		}
		if calls == 1 {
			return errors.New("transient")
		}
		count += len(b)
		return nil
	}), AccountDisabled, at, ids...)
	if count != 401 || calls != 4 {
		t.Fatal(count, calls)
	}
}

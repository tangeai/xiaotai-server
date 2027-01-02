package devicewatch

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"thing-connect/internal/queuehealth"
)

const (
	ShareRevoked    = "share_revoked"
	ShareLeft       = "share_left"
	Unbound         = "unbound"
	AccountDisabled = "account_disabled"
	RevokeWindow    = 180 * time.Second
	RevokeBatchSize = 200
	maxConcurrent   = 32
)

type RevokeEvent struct {
	DeviceID  string `json:"device_id"`
	Reason    string `json:"reason"`
	RevokedAt int64  `json:"revoked_at"`
	// Only for ordering an unbind delayed by the legacy MQTT publish against
	// a concurrent rebind in the same second. Never sent on the wire.
	CommittedNS int64 `json:"-"`
}

type PendingRevoke struct {
	RevokeEvent
	FirstEnqueuedMS int64  `json:"first_enqueued_ms"`
	ExpiresAtMS     int64  `json:"expires_at_ms"`
	Attempts        int    `json:"attempts"`
	Version         int64  `json:"version"`
	Lease           string `json:"-"`
}

type RevokeEnqueuer interface {
	EnqueueBatch(context.Context, []RevokeEvent) error
}

type BindingRevoker interface {
	RevokeEnqueuer
	CancelUnbound(ctx context.Context, deviceID string, boundAtSec int64) error
}

type RevokeBacklog struct {
	queuehealth.Backlog
	Enqueued, Delivered, Expired int64
}

type RevokeQueue interface {
	BindingRevoker
	Claim(context.Context, int, time.Duration) ([]PendingRevoke, error)
	Current(context.Context, PendingRevoke) (bool, error)
	Finish(ctx context.Context, item PendingRevoke, delivered bool, retryAfter time.Duration) (bool, error)
	Backlog(context.Context) (RevokeBacklog, error)
}

type RevokePublisher interface {
	// A device ACK timeout is (false,nil). Only transport failures return errors.
	PublishWatchRevoke(context.Context, RevokeEvent, time.Duration) (bool, error)
}

// RevokeAfterCommit keeps the original event timestamp across post-commit
// retries. The permission change is final even if the caller disconnects.
func RevokeAfterCommit(ctx context.Context, q RevokeEnqueuer, reason string, at time.Time, devices ...string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	for len(devices) > 0 {
		n := min(len(devices), RevokeBatchSize)
		batch := make([]RevokeEvent, n)
		for i, id := range devices[:n] {
			batch[i] = RevokeEvent{DeviceID: id, Reason: reason, RevokedAt: at.Unix(), CommittedNS: at.UnixNano()}
		}
		devices = devices[n:]
		err := q.EnqueueBatch(ctx, batch)
		if err != nil && ctx.Err() == nil {
			err = q.EnqueueBatch(ctx, batch)
		}
		if err != nil {
			slog.ErrorContext(ctx, "watch revoke enqueue failed after commit", "reason", reason, "count", n)
		}
	}
}

type RevokeDispatcher struct {
	queue                                 RevokeQueue
	publisher                             RevokePublisher
	wake                                  chan struct{}
	monitor                               *queuehealth.Monitor
	latest                                atomic.Pointer[RevokeBacklog]
	retries, enqueueFailed, publishFailed atomic.Int64
	redisErrors, brokerErrors             failureWindow
}

func NewRevokeDispatcher(q RevokeQueue, p RevokePublisher) *RevokeDispatcher {
	if q == nil || p == nil {
		panic("watch revocation requires queue and publisher")
	}
	d := &RevokeDispatcher{queue: q, publisher: p, wake: make(chan struct{}, 1)}
	d.monitor = queuehealth.NewWithMaxAge("watch_revoke", d, 240*time.Second)
	return d
}

func (d *RevokeDispatcher) signal() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *RevokeDispatcher) EnqueueBatch(ctx context.Context, events []RevokeEvent) error {
	err := d.queue.EnqueueBatch(ctx, events)
	d.redisErrors.record(time.Now(), err)
	if err != nil {
		d.enqueueFailed.Add(int64(len(events)))
	} else {
		d.signal()
	}
	return err
}

func (d *RevokeDispatcher) CancelUnbound(ctx context.Context, id string, boundAtSec int64) error {
	err := d.queue.CancelUnbound(ctx, id, boundAtSec)
	d.redisErrors.record(time.Now(), err)
	return err
}

func (d *RevokeDispatcher) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Add(1)
	go func() { defer wg.Done(); d.monitor.Run(ctx) }()
	slots := make(chan struct{}, maxConcurrent)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	d.signal()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-d.wake:
		}
		free := cap(slots) - len(slots)
		if free == 0 || ctx.Err() != nil {
			continue
		}
		claimCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		items, err := d.queue.Claim(claimCtx, free, 15*time.Second)
		cancel()
		d.redisErrors.record(time.Now(), err)
		if err != nil {
			continue
		}
		for _, item := range items {
			slots <- struct{}{}
			wg.Add(1)
			go func(item PendingRevoke) {
				defer wg.Done()
				d.deliver(ctx, item)
				<-slots
				if len(items) == free {
					d.signal()
				}
			}(item)
		}
	}
}

func retryDelay(attempt int) time.Duration {
	base := time.Duration(min(attempt, 3)) * 2 * time.Second
	return base - base/10 + time.Duration(rand.Int63n(int64(base/5)))
}

func (d *RevokeDispatcher) deliver(ctx context.Context, item PendingRevoke) {
	attempt, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	// A successful rebind or replacement may have invalidated the claim
	// while the worker was waiting to run.
	current, err := d.queue.Current(attempt, item)
	d.redisErrors.record(time.Now(), err)
	if err != nil || !current {
		return
	}
	ack, err := d.publisher.PublishWatchRevoke(attempt, item.RevokeEvent, 2*time.Second)
	if ctx.Err() == nil {
		d.brokerErrors.record(time.Now(), err)
		if err != nil {
			d.publishFailed.Add(1)
		}
	}
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer stop()
	ok, err := d.queue.Finish(finish, item, ack, retryDelay(item.Attempts+1))
	d.redisErrors.record(time.Now(), err)
	if err == nil && ok && !ack {
		d.retries.Add(1)
	}
}

// Keep Redis and MQTT streaks independent: successful Redis polls between
// attempts must not hide an ongoing publish outage.
type failureWindow struct {
	mu   sync.Mutex
	last [3]time.Time
}

func (w *failureWindow) record(now time.Time, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil {
		w.last = [3]time.Time{}
		return
	}
	w.last = [3]time.Time{w.last[1], w.last[2], now}
}

func (w *failureWindow) degraded(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.last[0].IsZero() && now.Sub(w.last[0]) <= 5*time.Minute
}

func (d *RevokeDispatcher) Backlog(ctx context.Context) (queuehealth.Backlog, error) {
	b, err := d.queue.Backlog(ctx)
	d.redisErrors.record(time.Now(), err)
	if err == nil {
		d.latest.Store(&b)
	}
	return b.Backlog, err
}

func (d *RevokeDispatcher) Health(ctx context.Context) error {
	if d.redisErrors.degraded(time.Now()) || d.brokerErrors.degraded(time.Now()) {
		return errors.New("watch revoke transport failures")
	}
	return d.monitor.Health(ctx)
}

func (d *RevokeDispatcher) Metrics() map[string]int64 {
	m := d.monitor.Metrics()
	b := d.latest.Load()
	if b == nil {
		b = &RevokeBacklog{}
	}
	m["watch_revoke_enqueued_total"] = b.Enqueued
	m["watch_revoke_delivered_total"] = b.Delivered
	m["watch_revoke_expired_total"] = b.Expired
	m["watch_revoke_retry_total"] = d.retries.Load()
	m["watch_revoke_enqueue_failed_total"] = d.enqueueFailed.Load()
	m["watch_revoke_publish_failed_total"] = d.publishFailed.Load()
	return m
}

package presence

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStartupListingMustCoverSubscriptionWindow(t *testing.T) {
	ctx := context.Background()
	subscribed := time.Now().Truncate(time.Millisecond)
	for _, tc := range []struct {
		name    string
		covered time.Time
	}{
		{"rapid restart", subscribed.Add(-time.Second)},
		{"no completed listing", time.Time{}},
		{"future listing", subscribed.Add(time.Hour)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &memoryStore{}
			store.cleared = tc.covered
			p := New(store, &failingConnections{}, nil)
			if err := p.Reconcile(ctx, &brokerList{err: errors.New("unavailable")}, subscribed); err == nil || p.reconcileLast.Load() != 0 {
				t.Fatal("startup reported coverage across a subscription gap")
			}
			list := &brokerList{pages: [][]Observation{{{ClientID: "tmp_during_restart"}}}}
			if err := p.Reconcile(ctx, list, subscribed); err != nil || p.reconcileLast.Load() == 0 || len(store.snapshot()) != 1 {
				t.Fatal("startup did not restore temporary connection", err)
			}
		})
	}
}

func TestLongPeerListingCoversStartupAndRunningGaps(t *testing.T) {
	ctx := context.Background()
	start := time.Now().Add(-90 * time.Second).Truncate(time.Millisecond)
	for _, tc := range []struct {
		name       string
		subscribed time.Time
	}{
		{"startup", start.Add(-time.Second)},
		{"equal subscription time", start},
		{"running", time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &memoryStore{}
			store.cleared = start
			p := New(store, &failingConnections{}, nil)
			p.lostAt.Store(start.Add(-time.Millisecond).UnixMilli())
			p.connections.gap.Store(true)
			unexpected := &brokerList{err: errors.New("duplicate listing")}
			if err := p.Reconcile(ctx, unexpected, tc.subscribed); err != nil || p.NeedsReconcile() || p.reconcileLast.Load() == 0 {
				t.Fatal("completed long listing not reused", err)
			}
			p.lostAt.Store(start.UnixMilli())
			if err := p.Reconcile(ctx, unexpected, tc.subscribed); err == nil || !p.NeedsReconcile() {
				t.Fatal("loss during listing incorrectly covered")
			}
		})
	}
}

// Each command must have a fresh short deadline, even under a two-minute
// listing context. Retaining the previous context checks prompt cancellation.
type deadlineProjection struct {
	memoryStore
	t        *testing.T
	previous context.Context
	calls    int
}

func (s *deadlineProjection) check(ctx context.Context) {
	s.t.Helper()
	if s.previous != nil && s.previous.Err() == nil {
		s.t.Error("previous Redis context still active")
	}
	deadline, ok := ctx.Deadline()
	if !ok || ctx.Err() != nil || time.Until(deadline) > 5*time.Second || time.Until(deadline) < 4*time.Second {
		s.t.Error("unexpected Redis deadline", deadline)
	}
	s.calls++
	s.previous = ctx
}

func (s *deadlineProjection) TryAcquireReconcileLock(ctx context.Context, _ string, _ time.Duration) (bool, error) {
	s.check(ctx)
	return true, nil
}
func (s *deadlineProjection) ReconcileBoundary(ctx context.Context) (time.Time, error) {
	s.check(ctx)
	return time.Time{}, nil
}
func (s *deadlineProjection) HasGap(ctx context.Context) (bool, error) {
	s.check(ctx)
	return true, nil
}
func (s *deadlineProjection) Project(ctx context.Context, _ []Observation) error {
	s.check(ctx)
	return nil
}
func (s *deadlineProjection) ClearGap(ctx context.Context, _ string, _ time.Time) error {
	s.check(ctx)
	return nil
}

func TestReconcileBoundsEachRedisOperation(t *testing.T) {
	store := &deadlineProjection{t: t}
	p := New(store, &failingConnections{}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	list := &brokerList{pages: [][]Observation{make([]Observation, BatchSize+1)}}
	if err := p.Reconcile(ctx, list, time.Now()); err != nil {
		t.Fatal(err)
	}
	if store.calls != 6 || store.previous.Err() == nil {
		t.Fatal("expected acquire, boundary, gap, two chunks and completion with individual deadlines")
	}
}

type stalledRenewal struct {
	memoryStore
	renewed bool
}

func (s *stalledRenewal) RenewReconcileLock(ctx context.Context, _ string, _ time.Duration) error {
	s.renewed = true
	<-ctx.Done()
	return ctx.Err()
}

type blockedListing struct{}

func (blockedListing) ListConnected(ctx context.Context, _ func([]Observation) error) error {
	<-ctx.Done()
	// Even a source returning success after cancellation must not clear a gap.
	return nil
}

func TestRenewalTimeoutAbortsBrokerListing(t *testing.T) {
	t.Parallel()
	store := &stalledRenewal{}
	p := New(store, &failingConnections{}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	start := time.Now()
	err := p.Reconcile(ctx, blockedListing{}, start)
	if !store.renewed || !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || time.Since(start) > 20*time.Second {
		t.Fatal("stalled renewal did not abort listing before lease expiry", err, time.Since(start))
	}
	if !store.cleared.IsZero() || p.reconcileLast.Load() != 0 || p.reconcileFailures.Load() != 1 {
		t.Fatal("lost lease published a completed listing")
	}
}

package presence

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"
)

type durableQueue struct {
	mu      sync.Mutex
	items   map[string]Observation
	gapAt   time.Time
	cleared time.Time
}

func (q *durableQueue) ClaimPending(context.Context) (ConnectionClaim, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var r []Observation
	for _, o := range q.items {
		r = append(r, o)
		if len(r) == BatchSize {
			break
		}
	}
	return ConnectionClaim{Batch: r}, nil
}
func (q *durableQueue) Ack(_ context.Context, claim ConnectionClaim) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, o := range claim.Batch {
		if q.items[o.ClientID] == o {
			delete(q.items, o.ClientID)
		}
	}
	return nil
}
func (q *durableQueue) MarkGap(_ context.Context, at time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if at.Before(q.cleared) {
		return nil
	}
	if at.After(q.gapAt) {
		q.gapAt = at
	}
	return nil
}
func (q *durableQueue) ClearGap(_ context.Context, _ string, listedFrom time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	listedFrom = listedFrom.Truncate(time.Millisecond)
	if listedFrom.After(q.cleared) {
		q.cleared = listedFrom
	}
	if q.gapAt.Before(listedFrom) {
		q.gapAt = time.Time{}
	}
	return nil
}
func (q *durableQueue) HasGap(context.Context) (bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return !q.gapAt.IsZero(), nil
}

func (q *durableQueue) ReconcileBoundary(context.Context) (time.Time, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.cleared, nil
}
func (q *durableQueue) TryAcquireReconcileLock(context.Context, string, time.Duration) (bool, error) {
	return true, nil
}
func (q *durableQueue) RenewReconcileLock(context.Context, string, time.Duration) error { return nil }
func (q *durableQueue) ReleaseReconcileLock(context.Context, string) error              { return nil }

type failingConnections struct {
	fail     bool
	received []Observation
}

func (s *failingConnections) LatestConnectedAt(context.Context, []string) (map[string]time.Time, error) {
	if s.fail {
		return nil, errors.New("mysql unavailable")
	}
	return map[string]time.Time{}, nil
}

func (s *failingConnections) SaveConnections(_ context.Context, b []Observation) error {
	if s.fail {
		return errors.New("mysql unavailable")
	}
	s.received = append(s.received, b...)
	return nil
}
func TestConnectionRecorderResumesPendingAfterRestart(t *testing.T) {
	o := Observation{ClientID: "sn_a", IP: "192.0.2.1", ConnectedAt: time.Now()}
	q := &durableQueue{items: map[string]Observation{"sn_a": o}}
	s := &failingConnections{fail: true}
	first := &connectionRecorder{store: s, queue: q}
	if _, err := first.flush(context.Background()); err == nil {
		t.Fatal("write failure hidden")
	}
	if len(q.items) != 1 {
		t.Fatal("failed SQL discarded pending IP")
	}
	s.fail = false
	restarted := &connectionRecorder{store: s, queue: q}
	if _, err := restarted.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.received) != 1 || len(q.items) != 0 {
		t.Fatal("pending IP not recovered")
	}
}
func TestMetadataGapPersistsBeyondHeartbeatTTL(t *testing.T) {
	projection := &memoryStore{}
	q := &projection.durableQueue
	p := New(projection, &failingConnections{}, nil)
	for i := 0; i < QueueSize; i++ {
		p.Observe(Observation{})
	}
	p.Observe(Observation{ClientID: "sn_a", IP: "192.0.2.1"})
	if err := p.apply(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	restarted := &connectionRecorder{store: &failingConnections{}, queue: q}
	if _, err := restarted.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	restarted.healthy.Store(true)
	if restarted.Ping(context.Background()) == nil {
		t.Fatal("gap silently recovered after restart")
	}
}

func (q *durableQueue) Backlog(context.Context) (ConnectionBacklog, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	result := ConnectionBacklog{Pending: int64(len(q.items))}
	for _, o := range q.items {
		if result.OldestAt.IsZero() || o.At.Before(result.OldestAt) {
			result.OldestAt = o.At
		}
	}
	return result, nil
}

func TestSuccessfulWritesDoNotHideOverdueBacklog(t *testing.T) {
	old := time.Now().Add(-ConnectionMaxPendingAge - time.Second)
	projection := &memoryStore{durableQueue: durableQueue{items: map[string]Observation{"sn_a": {ClientID: "sn_a", At: old, ConnectedAt: old, IP: "192.0.2.1"}}}}
	p := New(projection, &failingConnections{}, nil)
	r := p.connections
	if _, err := r.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.healthy.Store(true)
	p.lastSuccess.Store(time.Now().UnixNano())
	if p.Ping(context.Background()) != nil {
		t.Fatal("IP backlog blocked live coverage")
	}
	if p.PingConnections(context.Background()) == nil {
		t.Fatal("successful write masked overdue sampled backlog")
	}
	metrics := p.Metrics()
	if metrics["connection_pending"] != 1 || metrics["connection_oldest_pending_age_ms"] < ConnectionMaxPendingAge.Milliseconds() {
		t.Fatalf("metrics=%v", metrics)
	}
	if _, err := r.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := r.Ping(context.Background()); err != nil {
		t.Fatal("drained backlog did not recover:", err)
	}
	if p.Metrics()["connection_pending"] != 0 || p.Metrics()["connection_oldest_pending_age_ms"] != 0 {
		t.Fatal("drained metrics stale")
	}
}

func TestStaleConnectionSampleIsolatedFromCoverage(t *testing.T) {
	p := New(&memoryStore{}, &failingConnections{}, nil)
	p.lastSuccess.Store(time.Now().UnixNano())
	p.connections.healthy.Store(true)
	for _, measured := range []int64{0, time.Now().Add(-61 * time.Second).UnixMilli()} {
		p.connections.measuredMS.Store(measured)
		if p.PingConnections(context.Background()) == nil || p.Ping(context.Background()) != nil {
			t.Fatal("stale sample was not isolated")
		}
	}
}

type drainStore struct {
	failingConnections
	calls  []time.Time
	cancel context.CancelFunc
	t      *testing.T
}

func (s *drainStore) SaveConnections(ctx context.Context, b []Observation) error {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) < 4*time.Second || time.Until(deadline) > 5*time.Second {
		s.t.Error("save deadline", deadline)
	}
	s.calls = append(s.calls, time.Now())
	if len(s.calls) == 2 {
		s.cancel()
	}
	return nil
}

func TestRecorderContinuesFullBatchImmediately(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	q := &durableQueue{items: map[string]Observation{}}
	for i := 0; i < 2*BatchSize; i++ {
		id := strconv.Itoa(i)
		q.items[id] = Observation{ClientID: id}
	}
	s := &drainStore{cancel: cancel, t: t}
	r := connectionRecorder{queue: q, store: s}
	r.Run(ctx)
	if len(s.calls) != 2 || s.calls[1].Sub(s.calls[0]) >= 100*time.Millisecond {
		t.Fatalf("full batch stalled: %v", s.calls)
	}
}

func TestConnectionClaimOutlastsWriteAndAck(t *testing.T) {
	if ConnectionClaimLease != 15*time.Second || ConnectionClaimLease <= connectionSaveTimeout+connectionAckTimeout {
		t.Fatalf("lease %v must outlast save %v and Ack %v", ConnectionClaimLease, connectionSaveTimeout, connectionAckTimeout)
	}
}

package presence

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"
)

// ConnectionQueue retains the latest pending connection per device until SQL
// confirms it. Ack must compare the exact snapshot so it cannot remove a newer
// connection. Gap markers survive restarts until a broker listing that started
// after the latest loss clears them.
type ConnectionQueue interface {
	ClaimPending(context.Context) (ConnectionClaim, error)
	Ack(context.Context, ConnectionClaim) error
	MarkGap(ctx context.Context, lostAt time.Time) error
	HasGap(context.Context) (bool, error)
	Backlog(context.Context) (ConnectionBacklog, error)
}

// ConnectionClaimLease leaves headroom for a slow save, its acknowledgement
// and network latency before another worker can replay the batch.
const (
	ConnectionClaimLease  = 15 * time.Second
	connectionSaveTimeout = 5 * time.Second
	connectionAckTimeout  = 2 * time.Second
)

// ConnectionClaim binds an immutable batch to the lease that read it.
type ConnectionClaim struct {
	Lease string
	Batch []Observation
}

type ConnectionBacklog struct {
	Pending  int64
	OldestAt time.Time
}

// ConnectionMaxPendingAge bounds acceptable IP propagation delay, not capacity.
const ConnectionMaxPendingAge = 150 * time.Second

type connectionRecorder struct {
	pending    atomic.Int64
	oldestMS   atomic.Int64
	measuredMS atomic.Int64
	store      ConnectionStore
	queue      ConnectionQueue
	healthy    atomic.Bool
	gap        atomic.Bool
}

func (r *connectionRecorder) Ping(context.Context) error {
	if r.gap.Load() {
		return errors.New("presence: connection history gap requires reconciliation")
	}
	if !r.healthy.Load() {
		return errors.New("presence: connection persistence not ready")
	}
	if measured := r.measuredMS.Load(); measured == 0 || time.Since(time.UnixMilli(measured)) > time.Minute {
		return errors.New("presence: connection backlog sample stale")
	}
	if oldest := r.oldestMS.Load(); oldest > 0 && time.Since(time.UnixMilli(oldest)) > ConnectionMaxPendingAge {
		return errors.New("presence: connection backlog exceeds propagation deadline")
	}
	return nil
}

func (r *connectionRecorder) Run(ctx context.Context) {
	delay := time.Duration(0)
	for {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		full, err := r.flush(ctx)
		r.healthy.Store(err == nil)
		if err != nil {
			slog.Warn("presence connection persistence retry", "err", err)
			if delay < time.Second {
				delay = time.Second
			} else {
				delay *= 2
				if delay > 30*time.Second {
					delay = 30 * time.Second
				}
			}
		} else if full {
			delay = 0
		} else {
			delay = 100 * time.Millisecond
		}
	}
}

func (r *connectionRecorder) flush(parent context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	gap, err := r.queue.HasGap(ctx)
	if err != nil {
		return false, err
	}
	r.gap.Store(gap)
	backlog, err := r.queue.Backlog(ctx)
	if err != nil {
		return false, err
	}
	r.pending.Store(backlog.Pending)
	oldest := int64(0)
	if !backlog.OldestAt.IsZero() {
		oldest = backlog.OldestAt.UnixMilli()
	}
	r.oldestMS.Store(oldest)
	r.measuredMS.Store(time.Now().UnixMilli())
	claim, err := r.queue.ClaimPending(ctx)
	if err != nil || len(claim.Batch) == 0 {
		return false, err
	}
	saveCtx, stop := context.WithTimeout(parent, connectionSaveTimeout)
	defer stop()
	if err := r.store.SaveConnections(saveCtx, claim.Batch); err != nil {
		return false, err
	}
	ackCtx, finish := context.WithTimeout(parent, connectionAckTimeout)
	defer finish()
	return len(claim.Batch) == BatchSize, r.queue.Ack(ackCtx, claim)
}

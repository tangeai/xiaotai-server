package presence

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

const reconcileLease = 30 * time.Second

var errReconcileBusy = errors.New("presence: another instance is reconciling")

// ReconcileStore fences both lock maintenance and publication of completed
// listings. The boundary is the start time, never the end of a partial scan.
type ReconcileStore interface {
	TryAcquireReconcileLock(ctx context.Context, owner string, ttl time.Duration) (bool, error)
	RenewReconcileLock(ctx context.Context, owner string, ttl time.Duration) error
	ReleaseReconcileLock(ctx context.Context, owner string) error
	ReconcileBoundary(context.Context) (time.Time, error)
	ClearGap(ctx context.Context, owner string, listedFrom time.Time) error
}

// Reconcile elects one broker reader. Check shared state after trying the
// lease so all followers can adopt the same completed listing on one retry.
func (p *Projector) Reconcile(ctx context.Context, clients BrokerClients) (err error) {
	defer func() {
		if err != nil && !errors.Is(err, errReconcileBusy) {
			p.reconcileFailures.Add(1)
		}
	}()
	owner := uuid.NewString()
	acquired, err := p.store.TryAcquireReconcileLock(ctx, owner, reconcileLease)
	if err != nil {
		return err
	}
	if acquired {
		defer func() {
			release, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if e := p.store.ReleaseReconcileLock(release, owner); e != nil {
				slog.Warn("presence reconcile release failed", "err", e)
			}
		}()
	}

	covered, err := p.store.ReconcileBoundary(ctx)
	if err != nil {
		return err
	}
	if !covered.IsZero() && !covered.After(time.Now()) {
		recordLatest(&p.reconciledFrom, covered.UnixMilli())
	}
	if p.connections != nil {
		gap, err := p.store.HasGap(ctx)
		if err != nil {
			return err
		}
		p.connections.gap.Store(gap)
	}
	if age := time.Since(covered); age >= 0 && age < time.Minute && !p.NeedsReconcile() {
		// The reporter uses this instance's convergence time for cold starts.
		p.reconcileLast.Store(time.Now().UnixMilli())
		return nil
	}

	if !acquired {
		return errReconcileBusy
	}

	listCtx, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(reconcileLease / 3)
		defer ticker.Stop()
		for {
			select {
			case <-listCtx.Done():
				return
			case <-ticker.C:
				if err := p.store.RenewReconcileLock(listCtx, owner, reconcileLease); err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	defer func() { cancel(nil); <-done }()
	err = p.listConnections(listCtx, clients, owner)
	if err != nil && context.Cause(listCtx) != nil {
		return context.Cause(listCtx)
	}
	return err
}

// A page costs one primary-key lookup. Filtering only IP keeps every
// heartbeat renewal, including temporary sessions, in the projection.
func (p *Projector) filterPersisted(ctx context.Context, batch []Observation) error {
	if p.connections == nil {
		return nil
	}
	ids := make([]string, 0, len(batch))
	for _, o := range batch {
		if id, ok := strings.CutPrefix(o.ClientID, "sn_"); ok && o.IP != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	latest, err := p.connections.store.LatestConnectedAt(readCtx, ids)
	if err != nil {
		return err
	}
	for i, o := range batch {
		if at, ok := latest[strings.TrimPrefix(o.ClientID, "sn_")]; ok && !at.Before(o.ConnectedAt.Truncate(time.Millisecond)) {
			batch[i].IP = ""
		}
	}
	return nil
}

func (p *Projector) listConnections(ctx context.Context, clients BrokerClients, owner string) error {
	listedFrom := time.Now()
	var count int64
	err := clients.ListConnected(ctx, func(batch []Observation) error {
		if err := p.filterPersisted(ctx, batch); err != nil {
			return err
		}
		now := time.Now()
		for i := range batch {
			batch[i].At = now
			batch[i].ExpiresAt = now.Add(p.ttl(batch[i].ClientID))
			batch[i].Offline = false
		}
		for start := 0; start < len(batch); start += BatchSize {
			chunk := batch[start:min(start+BatchSize, len(batch))]
			if err := p.store.Project(ctx, chunk); err != nil {
				return err
			}
			for _, o := range chunk {
				p.recordActive(o)
			}
		}
		count += int64(len(batch))
		return nil
	})
	if err == nil {
		err = p.store.ClearGap(ctx, owner, listedFrom)
	}
	if err != nil {
		return err
	}
	recordLatest(&p.reconciledFrom, listedFrom.UnixMilli())
	slog.Info("presence broker reconciliation completed", "clients", count)
	p.reconcileClients.Store(count)
	p.reconcileLast.Store(time.Now().UnixMilli())
	return nil
}

// RunReconciler lists broker connections once at startup and again whenever
// observations are lost. clients returns nil while no broker API is
// configured; lost connection metadata then still requires manual handling.
func (p *Projector) RunReconciler(ctx context.Context, clients func() BrokerClients) {
	const interval = 5 * time.Second
	delay := time.Duration(0)
	startup := true
	consecutive := time.Duration(0)
	for {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = interval
		source := clients()
		if source == nil || (!startup && !p.NeedsReconcile()) {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err := p.Reconcile(callCtx, source)
		cancel()
		if errors.Is(err, errReconcileBusy) {
			continue
		}
		if err != nil {
			slog.Warn("presence broker reconciliation failed", "err", err)
			consecutive++
			delay = min(consecutive*interval, time.Minute)
			continue
		}
		startup, consecutive = false, 0
	}
}

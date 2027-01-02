package call

import (
	"context"
	"errors"
	"time"
)

const (
	reapBatchSize    = 64
	maxReapBatches   = 32
	reapBudget       = 3 * time.Second
	reapBacklogDelay = 200 * time.Millisecond
)

type ReapBatchResult struct {
	Processed int      `json:"processed"`
	Reclaimed []string `json:"reclaimed"`
}

type PresenceProbe func(context.Context) (bool, error)

// NewPresenceProbe gates a whole batch. Missing projections are meaningful
// only while both the local MQTT client and the Device fleet are healthy.
func NewPresenceProbe(ping func(context.Context) error, coversMissing PresenceProbe) PresenceProbe {
	if ping == nil || coversMissing == nil {
		panic("call presence requires broker and coverage probes")
	}
	return func(ctx context.Context) (bool, error) {
		if err := ping(ctx); err != nil {
			return false, err
		}
		return coversMissing(ctx)
	}
}

func (s *Service) UpdateRoomPolicy(p RoomPolicy) error {
	if p.RingTTL < time.Millisecond || p.AnsweredTTL <= p.RingTTL || p.ReapInterval < time.Millisecond || p.OfflineGrace < 0 || (p.OfflineGrace > 0 && p.OfflineGrace < time.Millisecond) {
		return errors.New("invalid call room durations")
	}
	s.policy.Store(&p)
	return nil
}

func (s *Service) RoomPolicy() RoomPolicy { return *s.policy.Load() }

func (s *Service) Metrics() map[string]int64 {
	return map[string]int64{"call_rooms_reclaimed_total": s.reclaimed.Load(), "call_reap_skipped_total": s.skipped.Load()}
}

// ReapOnce returns the delay before the next presence check. A full final
// batch may have left more due rooms, so probe again soon without spinning.
func (s *Service) ReapOnce(ctx context.Context) time.Duration {
	ctx, cancel := context.WithTimeout(ctx, reapBudget)
	defer cancel()
	policy := s.RoomPolicy()
	ok, err := s.probe(ctx)
	if err != nil || !ok {
		s.skipped.Add(1)
		return policy.ReapInterval
	}
	for i := 0; i < maxReapBatches; i++ {
		if ctx.Err() != nil {
			s.skipped.Add(1)
			return reapBacklogDelay
		}
		batch, err := s.store.ReapDue(ctx, reapBatchSize, policy)
		if err != nil {
			s.skipped.Add(1)
			if ctx.Err() != nil {
				return reapBacklogDelay
			}
			return policy.ReapInterval
		}
		s.reclaimed.Add(int64(len(batch.Reclaimed)))
		for _, id := range batch.Reclaimed {
			s.flush(ctx, id)
		}
		if batch.Processed < reapBatchSize {
			return policy.ReapInterval
		}
	}
	return reapBacklogDelay
}

func (s *Service) runReaper(ctx context.Context) {
	timer := time.NewTimer(s.RoomPolicy().ReapInterval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(s.ReapOnce(ctx))
		}
	}
}

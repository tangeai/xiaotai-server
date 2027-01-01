package call

import (
	"context"
	"errors"
	"time"
)

type ReapResult struct {
	Action        string `json:"action"`
	RoomID        string `json:"room_id"`
	NotifiedCount int    `json:"notified_count"`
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

func (s *Service) ReapOnce(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ok, err := s.probe(ctx)
	if err != nil || !ok {
		s.skipped.Add(1)
		return
	}
	ids, err := s.store.DueRooms(ctx, 64)
	if err != nil {
		s.skipped.Add(1)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			s.skipped.Add(1)
			return
		}
		result, err := s.store.ReapRoom(ctx, id, s.RoomPolicy())
		if err != nil {
			s.skipped.Add(1)
			return
		}
		if result.Action == "reclaimed" {
			s.reclaimed.Add(1)
			s.flush(ctx, id)
		}
	}
}

func (s *Service) runReaper(ctx context.Context) {
	timer := time.NewTimer(s.RoomPolicy().ReapInterval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.ReapOnce(ctx)
			timer.Reset(s.RoomPolicy().ReapInterval)
		}
	}
}

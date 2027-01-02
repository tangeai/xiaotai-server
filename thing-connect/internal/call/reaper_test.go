package call

import (
	"context"
	"errors"
	"testing"
	"time"
)

type reaperRooms struct {
	Rooms
	limit, checked, full int
	flushed              []string
	err                  error
}

func (r *reaperRooms) ReapDue(_ context.Context, limit int, _ RoomPolicy) (ReapBatchResult, error) {
	r.limit = limit
	r.checked++
	if r.checked <= r.full {
		return ReapBatchResult{Processed: limit}, nil
	}
	return ReapBatchResult{Processed: 3, Reclaimed: []string{"a", "b"}}, r.err
}

func (r *reaperRooms) ClaimRoomNotification(_ context.Context, _ time.Duration, room string) (Notification, bool, error) {
	r.flushed = append(r.flushed, room)
	return Notification{}, false, nil
}

func TestReapOnceChecksCoverageOnceAndBoundsBatch(t *testing.T) {
	var pings, reads int
	probe := NewPresenceProbe(func(ctx context.Context) error {
		pings++
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 3*time.Second {
			t.Error("missing batch deadline")
		}
		return nil
	}, func(context.Context) (bool, error) { reads++; return true, nil })
	rooms := &reaperRooms{full: 1}
	s := NewService(probe, rooms, publisherFunc(func(context.Context, Notification) error { return nil }))
	if delay := s.ReapOnce(context.Background()); delay != 5*time.Second || len(rooms.flushed) != 2 || rooms.flushed[0] != "a" || rooms.flushed[1] != "b" || s.Metrics()["call_rooms_reclaimed_total"] != 2 {
		t.Fatal(delay, rooms, s.Metrics())
	}
	if rooms.limit != 64 || rooms.checked != 2 || reads != 1 || pings != 1 {
		t.Fatal(rooms, reads, pings)
	}
	rooms.err = errors.New("redis unavailable")
	s.ReapOnce(context.Background())
	if rooms.checked != 3 || len(rooms.flushed) != 2 || s.Metrics()["call_reap_skipped_total"] != 1 {
		t.Fatal(rooms, s.Metrics())
	}
}

func TestReapOnceBacklogAndDrain(t *testing.T) {
	rooms := &reaperRooms{full: 32}
	s := NewService(func(context.Context) (bool, error) { return true, nil }, rooms, publisherFunc(func(context.Context, Notification) error { return nil }))
	if delay := s.ReapOnce(context.Background()); delay != 200*time.Millisecond || rooms.checked != 32 {
		t.Fatal(delay, rooms)
	}
	if delay := s.ReapOnce(context.Background()); delay != 5*time.Second || rooms.checked != 33 {
		t.Fatal(delay, rooms)
	}
}

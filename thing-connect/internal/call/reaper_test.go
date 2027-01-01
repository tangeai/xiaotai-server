package call

import (
	"context"
	"errors"
	"testing"
	"time"
)

type reaperRooms struct {
	Rooms
	limit, checked int
	err            error
}

func (r *reaperRooms) DueRooms(_ context.Context, limit int) ([]string, error) {
	r.limit = limit
	return []string{"a", "b"}, r.err
}
func (r *reaperRooms) ReapRoom(_ context.Context, _ string, _ RoomPolicy) (ReapResult, error) {
	r.checked++
	return ReapResult{Action: "alive"}, nil
}

func TestReapOnceChecksCoverageOnceAndBoundsBatch(t *testing.T) {
	var pings, reads int
	probe := NewPresenceProbe(func(ctx context.Context) error {
		pings++
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 10*time.Second {
			t.Error("missing batch deadline")
		}
		return nil
	}, func(context.Context) (bool, error) { reads++; return true, nil })
	rooms := &reaperRooms{}
	s := NewService(probe, rooms, publisherFunc(func(context.Context, Notification) error { return nil }))
	s.ReapOnce(context.Background())
	if rooms.limit != 64 || rooms.checked != 2 || reads != 1 || pings != 1 {
		t.Fatal(rooms, reads, pings)
	}
	rooms.err = errors.New("redis unavailable")
	s.ReapOnce(context.Background())
	if rooms.checked != 2 || s.Metrics()["call_reap_skipped_total"] != 1 {
		t.Fatal(rooms, s.Metrics())
	}
}

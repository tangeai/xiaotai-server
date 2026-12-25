package room

import (
	"context"
	"testing"
	"time"
)

// Record the work done under the room lock, including unchanged writes.
type presenceTx struct {
	Tx
	owner  int64
	a      Assignment
	r      Room
	l      Lease
	others []Lease

	scans, reads    int
	rooms, closures int
}

func (x *presenceTx) Owner(string) (int64, error)           { return x.owner, nil }
func (x *presenceTx) Assignment(string) (Assignment, error) { return x.a, nil }
func (x *presenceTx) Room(string, bool) (Room, error)       { return x.r, nil }
func (x *presenceTx) Lease(string) (Lease, error)           { x.reads++; return x.l, nil }
func (x *presenceTx) Leases(string) ([]Lease, error) {
	x.scans++
	return append([]Lease{x.l}, x.others...), nil
}
func (x *presenceTx) SaveRoom(r Room) error         { x.rooms++; x.r = r; return nil }
func (x *presenceTx) CloseAssignments(string) error { x.closures++; return nil }

type presenceRepo struct {
	Repository
	tx *presenceTx
}

func (r presenceRepo) Transaction(_ context.Context, f func(Tx) error) error { return f(r.tx) }

type onlineSignals struct{ Signals }

func (onlineSignals) Online(context.Context, string) bool { return true }

func presenceFixture(t *testing.T, now time.Time) (*Service, *presenceTx, Presence) {
	t.Helper()
	p := Presence{RoomID: "room", SessionID: "session1", Version: 3, State: "joined"}
	x := &presenceTx{
		owner: 2,
		a:     Assignment{DeviceID: "device", Owner: 2, RoomID: p.RoomID, Version: p.Version, SessionID: p.SessionID, Desired: "joined", State: "joined"},
		r:     Room{ID: p.RoomID, Owner: 1, Status: "active", CreatedAt: now.Add(-48 * time.Hour)},
		l:     Lease{DeviceID: "device", RoomID: p.RoomID, SessionID: p.SessionID, Version: p.Version, State: "joined", Expires: now.Add(30 * time.Second)},
	}
	s, err := New(presenceRepo{tx: x}, nil, onlineSignals{}, make([]byte, 32), DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now }
	return s, x, p
}

func TestCurrentLeaseSnapshot(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	s, x, _ := presenceFixture(t, now)
	x.others = []Lease{
		{State: "joined", Expires: now},
		{State: "ended", Expires: now.Add(time.Second)},
		{State: "connecting", Expires: now.Add(time.Second)},
	}
	current := func(count int, state string) {
		t.Helper()
		scans, reads := x.scans, x.reads
		a, err := s.Current(context.Background(), "device", 2)
		if err != nil || a.OnlineCount != count || a.State != state || x.scans != scans+1 || x.reads != reads+1 {
			t.Fatalf("current=%+v tx=%+v err=%v", a, x, err)
		}
	}
	current(1, "joined")
	x.l.Expires = now
	current(0, "connect_failed")
	if x.rooms != 0 || x.r.Status != "active" {
		t.Fatal("connecting lease must keep room active without a write")
	}
	x.others = nil
	current(0, "connect_failed")
	current(0, "connect_failed")
	if x.rooms != 1 || x.r.Status != "empty_grace" || x.r.EmptyDeadline == nil || !x.r.EmptyDeadline.Equal(now.Add(DefaultPolicy().EmptyTTL)) {
		t.Fatalf("empty grace: %+v", x)
	}
	x.l.Expires = now.Add(time.Second)
	current(1, "joined")
	if x.rooms != 2 || x.r.Status != "active" || x.r.EmptyDeadline != nil {
		t.Fatalf("reactivation: %+v", x)
	}
	x.l.Expires = now.Add(-25 * time.Hour)
	a, err := s.Current(context.Background(), "device", 2)
	if err != nil || a.State != "room_closed" || a.Version != 4 || x.closures != 1 || x.rooms != 3 || x.r.ReusableAt == nil || !x.r.ReusableAt.Equal(now.Add(DefaultPolicy().CodeCooldown)) {
		t.Fatalf("closure: %+v %+v %v", a, x, err)
	}
}

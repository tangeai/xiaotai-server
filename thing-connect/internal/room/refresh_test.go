package room

import (
	"context"
	"errors"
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

	scans, reads                         int
	rooms, assignments, leases, closures int
}

func (x *presenceTx) Owner(string) (int64, error)           { return x.owner, nil }
func (x *presenceTx) Assignment(string) (Assignment, error) { return x.a, nil }
func (x *presenceTx) Room(string, bool) (Room, error)       { return x.r, nil }
func (x *presenceTx) Lease(string) (Lease, error)           { x.reads++; return x.l, nil }
func (x *presenceTx) Leases(string) ([]Lease, error) {
	x.scans++
	return append([]Lease{x.l}, x.others...), nil
}
func (x *presenceTx) SaveLease(l Lease) error           { x.leases++; x.l = l; return nil }
func (x *presenceTx) SaveRoom(r Room) error             { x.rooms++; x.r = r; return nil }
func (x *presenceTx) SaveAssignment(a Assignment) error { x.assignments++; x.a = a; return nil }
func (x *presenceTx) CloseAssignments(string) error     { x.closures++; return nil }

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

func TestReportRenewal(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	for _, tc := range []struct {
		name   string
		change func(*presenceTx, *Presence)
		fast   bool
		want   error
	}{
		{"steady cross-owner room", func(*presenceTx, *Presence) {}, true, nil},
		{"above heartbeat", func(x *presenceTx, _ *Presence) { x.l.Expires = now.Add(15*time.Second + time.Microsecond) }, true, nil},
		{"heartbeat", func(x *presenceTx, _ *Presence) { x.l.Expires = now.Add(15 * time.Second) }, false, nil},
		{"near expiry", func(x *presenceTx, _ *Presence) { x.l.Expires = now.Add(time.Microsecond) }, false, nil},
		{"expiry", func(x *presenceTx, _ *Presence) { x.l.Expires = now }, false, ErrStale},
		{"unexpected expiry", func(x *presenceTx, _ *Presence) { x.l.Expires = now.Add(time.Hour) }, false, nil},
		{"first join", func(x *presenceTx, _ *Presence) { x.a.State = "connecting"; x.l.State = "connecting" }, false, nil},
		{"recover assignment", func(x *presenceTx, _ *Presence) { x.a.State = "suspended" }, false, nil},
		{"recover lease", func(x *presenceTx, _ *Presence) { x.l.State = "connecting" }, false, nil},
		{"recover room", func(x *presenceTx, _ *Presence) { x.r.Status = "empty_grace"; x.r.EmptyDeadline = &now }, false, nil},
		{"inconsistent closed time", func(x *presenceTx, _ *Presence) { x.r.ClosedAt = &now }, false, nil},
		{"different room row", func(x *presenceTx, _ *Presence) { x.r.ID = "other" }, false, nil},
		{"different assignment device", func(x *presenceTx, _ *Presence) { x.a.DeviceID = "other" }, false, nil},
		{"different lease device", func(x *presenceTx, _ *Presence) { x.l.DeviceID = "other" }, false, nil},
		{"deadline", func(x *presenceTx, _ *Presence) { x.r.EmptyDeadline = &now }, false, nil},
		{"assignment session", func(x *presenceTx, _ *Presence) { x.a.SessionID = "session2" }, false, nil},
		{"old session", func(_ *presenceTx, p *Presence) { p.SessionID = "session2" }, false, ErrStale},
		{"old assignment", func(x *presenceTx, _ *Presence) { x.a.Version++ }, false, ErrStale},
		{"old lease", func(x *presenceTx, _ *Presence) { x.l.Version-- }, false, ErrStale},
		{"switched room", func(x *presenceTx, _ *Presence) { x.a.RoomID = "other" }, false, ErrStale},
		{"old room lease", func(x *presenceTx, _ *Presence) { x.l.RoomID = "other" }, false, ErrStale},
		{"left", func(x *presenceTx, _ *Presence) { x.a.Desired = "left" }, false, ErrStale},
		{"rebound", func(x *presenceTx, _ *Presence) { x.owner++ }, false, ErrStale},
		{"ended", func(x *presenceTx, _ *Presence) { x.l.State = "ended" }, false, ErrStale},
		{"closed", func(x *presenceTx, _ *Presence) { x.r.Status = "closed" }, false, ErrNotFound},
		{"connecting", func(_ *presenceTx, p *Presence) { p.State = "connecting" }, false, nil},
		{"leave", func(_ *presenceTx, p *Presence) { p.State = "left" }, false, nil},
		{"failure", func(_ *presenceTx, p *Presence) { p.State = "connect_failed" }, false, nil},
		{"suspend", func(_ *presenceTx, p *Presence) { p.State = "suspended" }, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, x, p := presenceFixture(t, now)
			tc.change(x, &p)
			err := s.Report(context.Background(), "device", p)
			if !errors.Is(err, tc.want) {
				t.Fatalf("report=%v want %v", err, tc.want)
			}
			if err != nil {
				if x.leases+x.assignments+x.rooms+x.scans != 0 {
					t.Fatalf("stale write: %+v", x)
				}
				return
			}
			full := 1
			if tc.fast {
				full = 0
			}
			if x.reads != 1 || x.leases != 1 || x.assignments != full || x.scans != full || x.rooms != full {
				t.Fatalf("work: %+v", x)
			}
			if p.State == "joined" && (!x.l.Expires.Equal(now.Add(DefaultPolicy().Lease)) || x.l.State != "joined" || x.r.Status != "active" || x.r.EmptyDeadline != nil) {
				t.Fatalf("renewal: %+v", x)
			}
		})
	}
}

func TestReportUsesCurrentHeartbeatAndLease(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	s, x, p := presenceFixture(t, now)
	policy := DefaultPolicy()
	policy.Heartbeat = 30 * time.Second
	policy.Lease = 90 * time.Second
	if err := s.UpdatePolicy(policy); err != nil {
		t.Fatal(err)
	}
	// Exactly one heartbeat remains, so the first report must reconcile.
	for i := 0; i < 2; i++ {
		if err := s.Report(context.Background(), "device", p); err != nil {
			t.Fatal(err)
		}
		if x.scans != 1 || x.rooms != 1 || x.leases != i+1 || !x.l.Expires.Equal(now.Add(policy.Lease)) {
			t.Fatalf("report %d: %+v", i, x)
		}
	}
}

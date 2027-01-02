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

	scans, reads                                                  int
	rooms, closures                                               int
	transactions, roomLocks, assignmentLocks, assignments, leases int
	beforeLock                                                    func()
}

func (x *presenceTx) OwnerReadOnly(string) (int64, error)                { return x.owner, nil }
func (x *presenceTx) HasDeviceShareReadOnly(string, int64) (bool, error) { return false, nil }
func (x *presenceTx) AssignmentSnapshot(string) (Assignment, error)      { return x.a, nil }
func (x *presenceTx) RoomSnapshot(string) (Room, error)                  { return x.r, nil }
func (x *presenceTx) LockAssignment(string) (Assignment, error)          { x.assignmentLocks++; return x.a, nil }
func (x *presenceTx) SaveAssignment(a Assignment) error                  { x.assignments++; x.a = a; return nil }
func (x *presenceTx) SaveLease(l Lease) error                            { x.leases++; x.l = l; return nil }
func (x *presenceTx) Owner(string) (int64, error)                        { return x.owner, nil }
func (x *presenceTx) Assignment(string) (Assignment, error)              { return x.a, nil }
func (x *presenceTx) Room(string, bool) (Room, error)                    { x.roomLocks++; return x.r, nil }
func (x *presenceTx) Lease(string) (Lease, error)                        { x.reads++; return x.l, nil }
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

func (r presenceRepo) Snapshot(_ context.Context, f func(Snapshot) error) error { return f(r.tx) }
func (r presenceRepo) Transaction(_ context.Context, f func(Tx) error) error {
	r.tx.transactions++
	if r.tx.beforeLock != nil {
		r.tx.beforeLock()
	}
	return f(r.tx)
}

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
		scans, transactions := x.scans, x.transactions
		a, err := s.Current(context.Background(), "device", 2)
		if err != nil || a.OnlineCount != count || a.State != state || x.scans != scans+1+(x.transactions-transactions) || x.reads != 0 {
			t.Fatalf("current=%+v tx=%+v err=%v", a, x, err)
		}
	}
	current(1, "joined")
	x.l.Expires = now
	current(0, "connect_failed")
	if x.transactions != 0 || x.rooms != 0 || x.r.Status != "active" {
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

func TestCurrentRechecksTransitionUnderLock(t *testing.T) {
	now := time.Now()
	s, x, _ := presenceFixture(t, now)
	x.l.Expires = now.Add(-25 * time.Hour)
	x.beforeLock = func() { x.l.Expires = now.Add(time.Minute) }
	a, err := s.Current(context.Background(), "device", 2)
	if err != nil || a.OnlineCount != 1 || a.State != "joined" || x.roomLocks != 1 || x.rooms != 0 || x.closures != 0 {
		t.Fatal(a, err, x)
	}
}

func TestJoinedHeartbeatOnlyWritesChangedState(t *testing.T) {
	now := time.Now()
	s, x, p := presenceFixture(t, now)
	x.a.State, x.l.State = "connecting", "connecting"
	for i := 1; i <= 2; i++ {
		if err := s.Report(context.Background(), "device", p); err != nil {
			t.Fatal(err)
		}
		if x.scans+x.rooms+x.roomLocks != 0 || x.assignmentLocks != i || x.leases != i || x.assignments != 1 || x.a.State != "joined" || x.l.State != "joined" || !x.l.Expires.Equal(now.Add(DefaultPolicy().Lease)) {
			t.Fatalf("heartbeat %d: %+v", i, x)
		}
	}
}

func TestReportLockedFallback(t *testing.T) {
	now := time.Now()
	for _, scenario := range []string{"waiting_join", "empty_grace", "deadline", "closed", "connecting", "suspended", "left", "connect_failed", "ended", "expired", "session", "version", "room"} {
		t.Run(scenario, func(t *testing.T) {
			s, x, p := presenceFixture(t, now)
			var want error
			switch scenario {
			case "waiting_join", "empty_grace":
				x.r.Status = scenario
				x.r.EmptyDeadline = &now
			case "deadline":
				x.r.EmptyDeadline = &now
			case "closed":
				x.r.Status = scenario
				want = ErrNotFound
			case "connecting", "suspended", "left", "connect_failed":
				p.State = scenario
			case "ended":
				x.l.State = "ended"
				want = ErrStale
			case "expired":
				x.l.Expires = now
				want = ErrStale
			case "session":
				x.l.SessionID = "another-session"
				want = ErrStale
			case "version":
				x.l.Version++
				want = ErrStale
			case "room":
				x.l.RoomID = "another-room"
				want = ErrStale
			}
			err := s.Report(context.Background(), "device", p)
			if !errors.Is(err, want) || x.roomLocks != 1 {
				t.Fatalf("fallback: %+v %v", x, err)
			}
			if want != nil {
				if x.rooms+x.leases+x.assignments != 0 {
					t.Fatalf("stale write: %+v", x)
				}
			} else if x.rooms != 1 || x.scans != 1 || x.assignments != 1 || x.leases != 1 || (p.State == "joined" && (x.r.Status != "active" || x.r.EmptyDeadline != nil)) {
				t.Fatalf("missing refresh: %+v", x)
			}
		})
	}
}

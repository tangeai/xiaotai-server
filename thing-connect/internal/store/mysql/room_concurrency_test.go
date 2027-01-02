package mysql_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/room"
	mysqlstore "thing-connect/internal/store/mysql"
)

// Count attempts inside the retry loop, so a 1205/1213 followed by a
// successful retry cannot make the concurrency test pass.
type observedRoomStore struct {
	*mysqlstore.RoomStore
	attempts     atomic.Int64
	beforeCommit func()
}

func (s *observedRoomStore) Transaction(ctx context.Context, fn func(room.Tx) error) error {
	return s.RoomStore.Transaction(ctx, func(tx room.Tx) error {
		s.attempts.Add(1)
		if err := fn(tx); err != nil {
			return err
		}
		if s.beforeCommit != nil {
			s.beforeCommit()
		}
		return nil
	})
}

func activeIntercom(t *testing.T, db *sqlx.DB, n int) ([]string, room.Presence) {
	t.Helper()
	prefix := uniqueDevID()
	p := room.Presence{RoomID: "group_room_" + prefix, Version: 1, SessionID: "session-" + prefix, State: "joined"}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO call_rooms(room_id,room_code,owner_user_id,status,participant_limit) VALUES(?,'012345',1,'active',100)", p.RoomID); err != nil {
		t.Fatal(err)
	}
	devices := make([]string, n)
	for i := range devices {
		id := fmt.Sprintf("%s-%d", prefix, i)
		devices[i] = id
		if _, err = tx.Exec("INSERT INTO device_bind(device_id,user_id) VALUES(?,1)", id); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec("INSERT INTO call_assignments(device_id,owner_user_id,room_id,desired_state,assignment_version,state,session_id) VALUES(?,1,?,'joined',1,'joined',?)", id, p.RoomID, p.SessionID); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec("INSERT INTO call_leases(device_id,room_id,session_id,assignment_version,state,expires_at) VALUES(?,?,?,1,'joined',?)", id, p.RoomID, p.SessionID, time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return devices, p
}

func intercomService(t *testing.T, repo room.Repository, issuer room.TokenIssuer) *room.Service {
	t.Helper()
	svc, err := room.New(repo, issuer, roomSignalsStub{}, make([]byte, 32), room.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestIntercomConcurrentJoinedAndCurrent(t *testing.T) {
	db := openTestDB(t)
	db.SetMaxOpenConns(32)
	db.SetMaxIdleConns(32)
	ids, p := activeIntercom(t, db, 100)
	repo := &observedRoomStore{RoomStore: mysqlstore.NewRoomStore(db)}
	svc := intercomService(t, repo, roomTokenStub{})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Hold the room exclusively for the entire round. Even a no-op room
	// UPDATE or locking SELECT would have to wait for this transaction.
	lock, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	var id string
	if err = lock.QueryRow("SELECT room_id FROM call_rooms WHERE room_id=? FOR UPDATE", p.RoomID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	const rounds = 3
	for _, device := range ids {
		wg.Add(2)
		go func(device string) {
			defer wg.Done()
			<-start
			for i := 0; i < rounds; i++ {
				if e := svc.Report(ctx, device, p); e != nil {
					t.Error(e)
					return
				}
			}
		}(device)
		go func(device string) {
			defer wg.Done()
			<-start
			for i := 0; i < rounds; i++ {
				a, e := svc.Current(ctx, device, 1)
				if e != nil || a.OnlineCount != len(ids) || a.State != "joined" || a.RoomID != p.RoomID {
					t.Errorf("current=%+v err=%v", a, e)
					return
				}
			}
		}(device)
	}
	before := time.Now()
	close(start)
	wg.Wait()
	t.Logf("%d devices, %d reports and %d reads under room X lock in %s, write attempts=%d", len(ids), rounds*len(ids), rounds*len(ids), time.Since(before), repo.attempts.Load())
	if repo.attempts.Load() != rounds*int64(len(ids)) {
		t.Fatal("unexpected fallback, retry or write")
	}
}

func TestIntercomCurrentReadOnly(t *testing.T) {
	db := openTestDB(t)
	db.SetMaxOpenConns(4)
	ids, p := activeIntercom(t, db, 1)
	repo := mysqlstore.NewRoomStore(db)
	svc := intercomService(t, repo, roomTokenStub{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	missing := uniqueDevID()
	if _, err := db.Exec("INSERT INTO device_bind(device_id,user_id) VALUES(?,1)", missing); err != nil {
		t.Fatal(err)
	}
	a, err := svc.Current(ctx, missing, 1)
	if err != nil || a.State != "left" || a.Desired != "left" || a.DeviceID != missing || a.Version != 0 {
		t.Fatal(a, err)
	}
	var n int
	if err = db.Get(&n, "SELECT COUNT(*) FROM call_assignments WHERE device_id=?", missing); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	lock, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	for _, table := range []string{"device_bind", "call_assignments", "call_leases"} {
		var device string
		if err = lock.QueryRow("SELECT device_id FROM "+table+" WHERE device_id=? FOR UPDATE", ids[0]).Scan(&device); err != nil {
			t.Fatal(err)
		}
	}
	var id string
	if err = lock.QueryRow("SELECT room_id FROM call_rooms WHERE room_id=? FOR UPDATE", p.RoomID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	a, err = svc.Current(ctx, ids[0], 1)
	if err != nil || a.OnlineCount != 1 || a.State != "joined" {
		t.Fatal(a, err)
	}
	if err = lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	// Commit a leave from another connection between consistent reads.
	err = repo.Snapshot(ctx, func(view room.Snapshot) error {
		if _, e := view.OwnerReadOnly(ids[0]); e != nil {
			return e
		}
		if _, e := svc.Change(ctx, room.Operation{Kind: "leave", DeviceID: ids[0], UserID: 1}); e != nil {
			return e
		}
		a, e := view.AssignmentSnapshot(ids[0])
		if e != nil {
			return e
		}
		if a.Desired != "joined" {
			return fmt.Errorf("mixed assignment generations: %+v", a)
		}
		l, e := view.Lease(ids[0])
		if e != nil {
			return e
		}
		if l.State != "joined" {
			return fmt.Errorf("mixed lease generations: %+v", l)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIntercomReportSerializesWithLeaveAndUnbind(t *testing.T) {
	for _, kind := range []string{"leave", "unbind"} {
		t.Run(kind, func(t *testing.T) {
			db := openTestDB(t)
			db.SetMaxOpenConns(4)
			ids, p := activeIntercom(t, db, 1)
			device := ids[0]
			repo := mysqlstore.NewRoomStore(db)
			svc := intercomService(t, repo, roomTokenStub{})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			held, resume := make(chan struct{}), make(chan struct{})
			paused := intercomService(t, &observedRoomStore{RoomStore: repo, beforeCommit: func() {
				close(held)
				select {
				case <-resume:
				case <-ctx.Done():
				}
			}}, roomTokenStub{})
			result := make(chan error, 1)
			go func() { result <- paused.Report(ctx, device, p) }()
			select {
			case <-held:
			case err := <-result:
				t.Fatalf("did not renew: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if kind == "unbind" {
				// User-server's binding write is independent of the assignment lock.
				if _, err := db.ExecContext(ctx, "UPDATE device_bind SET user_id=0 WHERE device_id=?", device); err != nil {
					t.Fatal(err)
				}
			}
			transition := func(ctx context.Context) error {
				if kind == "unbind" {
					return svc.Unbind(ctx, device)
				}
				_, err := svc.Change(ctx, room.Operation{DeviceID: device, Kind: "leave", UserID: 1})
				return err
			}
			blocked, stop := context.WithTimeout(ctx, 150*time.Millisecond)
			err := transition(blocked)
			stop()
			close(resume)
			if e := <-result; e != nil {
				t.Fatal(e)
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("transition bypassed assignment lock: %v", err)
			}
			if err = transition(ctx); err != nil {
				t.Fatal(err)
			}
			want := room.ErrStale
			if kind == "unbind" {
				want = room.ErrForbidden
			}
			if err = svc.Report(ctx, device, p); !errors.Is(err, want) {
				t.Fatalf("late heartbeat: %v", err)
			}
			var n int
			if err = db.Get(&n, "SELECT COUNT(*) FROM call_assignments a JOIN call_leases l USING(device_id) WHERE device_id=? AND a.assignment_version=2 AND a.desired_state='left' AND l.state='ended'", device); err != nil || n != 1 {
				t.Fatal(n, err)
			}
		})
	}
}

func TestIntercomConnectRechecksSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		want        error
	}{
		{"owner", "UPDATE device_bind SET user_id=0 WHERE device_id=?", room.ErrForbidden},
		{"assignment", "UPDATE call_assignments SET assignment_version=2 WHERE device_id=?", room.ErrStale},
		{"session", "UPDATE call_leases SET session_id='new-session' WHERE device_id=?", room.ErrStale},
		{"version", "UPDATE call_leases SET assignment_version=2 WHERE device_id=?", room.ErrStale},
		{"room", "UPDATE call_leases SET room_id='other' WHERE device_id=?", room.ErrStale},
		{"expiry", "UPDATE call_leases SET expires_at=NOW() WHERE device_id=?", room.ErrStale},
		{"ended", "UPDATE call_leases SET state='ended' WHERE device_id=?", room.ErrStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openTestDB(t)
			ids, p := activeIntercom(t, db, 1)
			repo := &observedRoomStore{RoomStore: mysqlstore.NewRoomStore(db)}
			svc := intercomService(t, repo, roomTokenStub{before: func() {
				if _, err := db.Exec(tc.query, ids[0]); err != nil {
					t.Fatal(err)
				}
			}})
			svc.RecordConnect = func(string) { t.Error("counted rejected token") }
			token, err := svc.Connect(context.Background(), ids[0], p)
			if !errors.Is(err, tc.want) || token.Token != "" || repo.attempts.Load() != 1 {
				t.Fatal(token, err, repo.attempts.Load())
			}
		})
	}
}

func TestIntercomReportBoundaryTransitions(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name, setup, state string
		want               error
		roomState          string
	}{
		{"waiting", "UPDATE call_rooms SET status='waiting_join',empty_deadline=NOW() WHERE room_id=?", "joined", nil, "active"},
		{"empty", "UPDATE call_rooms SET status='empty_grace',empty_deadline=NOW() WHERE room_id=?", "joined", nil, "active"},
		{"deadline", "UPDATE call_rooms SET empty_deadline=NOW() WHERE room_id=?", "joined", nil, "active"},
		{"closed", "UPDATE call_rooms SET status='closed' WHERE room_id=?", "joined", room.ErrNotFound, "closed"},
		{"expired", "UPDATE call_leases SET expires_at=NOW() WHERE room_id=?", "joined", room.ErrStale, "active"},
		{"ended", "UPDATE call_leases SET state='ended' WHERE room_id=?", "joined", room.ErrStale, "active"},
		{"session", "UPDATE call_leases SET session_id='other-session' WHERE room_id=?", "joined", room.ErrStale, "active"},
		{"version", "UPDATE call_leases SET assignment_version=2 WHERE room_id=?", "joined", room.ErrStale, "active"},
		{"room", "UPDATE call_leases SET room_id='other' WHERE room_id=?", "joined", room.ErrStale, "active"},
		{"left", "", "left", nil, "empty_grace"},
		{"suspended", "", "suspended", nil, "empty_grace"},
		{"connect_failed", "", "connect_failed", nil, "empty_grace"},
		{"connecting", "", "connecting", nil, "active"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			devices, p := activeIntercom(t, db, 1)
			p.State = tc.state
			repo := &observedRoomStore{RoomStore: mysqlstore.NewRoomStore(db)}
			svc := intercomService(t, repo, roomTokenStub{})
			if tc.setup != "" {
				if _, err := db.Exec(tc.setup, p.RoomID); err != nil {
					t.Fatal(err)
				}
			}
			attempts := int64(1)
			if p.State == "joined" {
				attempts++
			}
			if err := svc.Report(ctx, devices[0], p); !errors.Is(err, tc.want) || repo.attempts.Load() != attempts {
				t.Fatal(err, repo.attempts.Load())
			}
			var state string
			var empty bool
			if err := db.QueryRow("SELECT status,empty_deadline IS NOT NULL FROM call_rooms WHERE room_id=?", p.RoomID).Scan(&state, &empty); err != nil || state != tc.roomState || empty != (state == "empty_grace") {
				t.Fatal(state, empty, err)
			}
		})
	}
}

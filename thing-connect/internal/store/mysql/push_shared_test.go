package mysql_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"thing-connect/internal/deviceshare"
	"thing-connect/internal/push"
	m "thing-connect/internal/store/mysql"
)

func TestSharedAlarmLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	s := m.NewPushStore(db)
	shares := m.NewDeviceShares(db)
	owner, guest, stranger := seedUser(t, db), seedUser(t, db), seedUser(t, db)
	device, _ := seedPool(t, db)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(q, args...); must(err) }
	exec("INSERT INTO device_bind(device_id,user_id,bind_time) VALUES(?,?,NOW())", device, owner)
	t.Cleanup(func() {
		for _, table := range []string{"push_delivery", "push_event", "push_window", "push_session"} {
			exec("DELETE FROM "+table+" WHERE device_id=?", device)
		}
		for _, u := range []int64{owner, guest} {
			exec("DELETE s FROM push_subscription s JOIN push_recipient r ON r.generation=s.generation WHERE r.user_id=?", u)
			exec("DELETE FROM push_recipient WHERE user_id=?", u)
		}
		cleanBind(t, db, device)
	})
	var bind string
	must(db.Get(&bind, "SELECT CONCAT(id,':',binding_revision) FROM device_bind WHERE device_id=?", device))
	join := func(seq byte) int64 {
		digest := deviceshare.Digest{seq}
		_, err := shares.CreateInvite(ctx, owner, device, digest, 900)
		must(err)
		id, _, _, err := shares.ClaimInvite(ctx, guest, digest)
		must(err)
		return id
	}
	first := join(1)
	if _, err := s.Preference(ctx, stranger, device, "alarm", false, nil); !errors.Is(err, push.ErrForbidden) {
		t.Fatal("unrelated user", err)
	}
	if _, err := s.Preference(ctx, guest, device, "crying", false, nil); !errors.Is(err, push.ErrForbidden) {
		t.Fatal("legacy preference", err)
	}
	prepare := func(u int64) string {
		id, _, err := s.PrepareDevice(ctx, u, "app", fmt.Sprintf("%s-%d", device, u), push.AlarmTemplate, device, "demo")
		must(err)
		return id
	}
	grant := func(u int64, interval int) {
		id := prepare(u)
		must(s.Confirm(ctx, u, id, false))
		must(s.Report(ctx, u, id, "accept"))
		_, err := s.Preference(ctx, u, device, "alarm", true, &interval)
		must(err)
		ok, err := s.HasDeviceGrant(ctx, u, "app", push.AlarmTemplate, device)
		must(err)
		if !ok {
			t.Fatal("missing grant")
		}
	}
	grant(guest, 60)
	// A DATETIME scan would attach the driver's loc to a UTC wall clock.
	var micros int64
	must(db.Get(&micros, "SELECT CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(6))*1000000 AS SIGNED)"))
	now := time.UnixMicro(micros).UTC()
	send := func(name string, occurred time.Time, want string) {
		t.Helper()
		event := push.Event{ID: name + ":alarm", Device: device, Bind: bind, Kind: "alarm", LabelText: "测试", Registered: now, Occurred: occurred}
		for i := 0; i < 2; i++ {
			outcome, err := s.Admit(ctx, event, "app", push.AlarmTemplate)
			must(err)
			if outcome != want {
				t.Fatalf("%s outcome %s want %s", name, outcome, want)
			}
		}
	}
	send("before", now.Add(-10*time.Second), "unsubscribed")
	send("guestOnly", now, "queued")
	grant(owner, 600)
	exec("UPDATE push_window SET last_admitted=UTC_TIMESTAMP(6)-INTERVAL 70 SECOND WHERE device_id=? AND user_id=?", device, guest)
	send("both", now, "queued")
	exec("UPDATE push_window SET last_admitted=UTC_TIMESTAMP(6)-INTERVAL 70 SECOND WHERE device_id=? AND user_id=?", device, guest)
	send("guestAgain", now, "queued")
	var counts []struct {
		UserID int64 `db:"user_id"`
		N      int
	}
	must(db.Select(&counts, "SELECT user_id,COUNT(*) AS n FROM push_delivery WHERE device_id=? GROUP BY user_id ORDER BY user_id", device))
	if len(counts) != 2 || counts[0].UserID != owner || counts[0].N != 1 || counts[1].UserID != guest || counts[1].N != 3 {
		t.Fatalf("unexpected fanout %+v", counts)
	}
	claim := func() *push.Delivery {
		t.Helper()
		d, err := s.ClaimPush(ctx)
		must(err)
		if d == nil {
			t.Fatal("missing delivery")
		}
		return d
	}
	d := claim()
	_, err := s.Reference(ctx, guest, d.Reference)
	must(err)
	if _, err := s.Reference(ctx, owner, d.Reference); !errors.Is(err, push.ErrExpired) {
		t.Fatal("cross-account reference", err)
	}
	ok, err := s.ReserveSend(ctx, *d)
	must(err)
	if !ok {
		t.Fatal("valid guest send rejected")
	}
	must(s.FinishPush(ctx, *d, push.Accepted))
	own := claim()
	_, err = s.Reference(ctx, owner, own.Reference)
	must(err)
	must(s.FinishPush(ctx, *own, push.Accepted))
	leased := claim()
	pending := prepare(guest)
	_, err = shares.RevokeShare(ctx, owner, first)
	must(err)
	second := join(2)
	if err := s.Confirm(ctx, guest, pending, false); !errors.Is(err, push.ErrBinding) {
		t.Fatal("old session", err)
	}
	if _, err := s.Reference(ctx, guest, d.Reference); !errors.Is(err, push.ErrExpired) {
		t.Fatal("old reference", err)
	}
	if ok, err := s.HasDeviceGrant(ctx, guest, "app", push.AlarmTemplate, device); err != nil || ok {
		t.Fatal("old grant", err)
	}
	grant(guest, 60)
	if ok, err := s.ReserveSend(ctx, *leased); err != nil || ok {
		t.Fatal("stale send", err)
	}
	if d, err := s.ClaimPush(ctx); err != nil || d != nil {
		t.Fatal("stale claim", err)
	}
	_, err = shares.LeaveShare(ctx, guest, second)
	must(err)
	if _, err := s.Preference(ctx, guest, device, "alarm", false, nil); !errors.Is(err, push.ErrForbidden) {
		t.Fatal("left share", err)
	}
	if ok, err := s.HasDeviceGrant(ctx, owner, "app", push.AlarmTemplate, device); err != nil || !ok {
		t.Fatal("owner grant", err)
	}
}

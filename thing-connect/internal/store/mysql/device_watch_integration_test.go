package mysql_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/devicewatch"
	"thing-connect/internal/model"
	"thing-connect/internal/presence/redisview"
	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestDeviceWatchChecksCurrentAccessOnEveryOpen(t *testing.T) {
	ctx := context.Background()
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) int64 {
		t.Helper()
		r, err := db.Exec(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	const deviceID = "DEVICE-WATCH-QA"
	owner := exec(`INSERT INTO users(email,password,bind_quota) VALUES('owner-watch@fixture.test','fixture',8)`)
	guest := exec(`INSERT INTO users(email,password,bind_quota) VALUES('guest-watch@fixture.test','fixture',0)`)
	exec(`INSERT INTO device_pool(device_id,device_key,status) VALUES(?,'fixture',1)`, deviceID)
	exec(`INSERT INTO device_bind(device_id,device_name,user_id,last_user_id,bind_time) VALUES(?,'查看测试',?,?,NOW())`, deviceID, owner, owner)
	defer func() {
		exec(`DELETE FROM device_bind_log WHERE device_id=?`, deviceID)
		exec(`DELETE FROM device_profile WHERE device_id=?`, deviceID)
		exec(`DELETE FROM device_bind WHERE device_id=?`, deviceID)
		exec(`DELETE FROM device_pool WHERE device_id=?`, deviceID)
		exec(`DELETE FROM users WHERE id IN (?,?)`, owner, guest)
	}()
	sharing, err := deviceshare.New(mysqlstore.NewDeviceShares(db), redisview.DeviceList{Client: rdb}, deviceshare.Policy{InviteTTLMinutes: 15}, testenv.DiscardWatchRevokes{})
	if err != nil {
		t.Fatal(err)
	}
	claims := 0
	sharing.RecordClaim = func(id string) {
		if id != deviceID {
			t.Error("wrong claimed device")
		}
		claims++
	}
	claim := func() int64 {
		t.Helper()
		invite, err := sharing.CreateInvite(ctx, owner, deviceID)
		if err != nil {
			t.Fatal(err)
		}
		id, err := sharing.ClaimInvite(ctx, guest, invite.Token)
		if err != nil {
			t.Fatal(err)
		}
		before := claims
		if _, err := sharing.ClaimInvite(ctx, guest, invite.Token); err != nil || claims != before || claims == 0 {
			t.Fatal("claim replay", claims, err)
		}
		return id
	}
	share := claim()
	watching := devicewatch.New(mysqlstore.NewDeviceWatch(db))
	opens := 0
	var ownerRole bool
	watching.RecordOpen = func(id string, isOwner bool) {
		ownerRole = isOwner
		if id != deviceID {
			t.Error("wrong watched device")
		}
		opens++
	}
	allow := func(user int64) {
		t.Helper()
		before := opens
		c, err := watching.Open(ctx, "device-watch-qa", user)
		if ownerRole != (user == owner) || opens != before+1 {
			t.Error("watch not counted")
		}
		if err != nil || c.IsOwner != (user == owner) || c.BindingRevision != 1 || c.DeviceName != "查看测试" || c.DeviceKey != "fixture" {
			t.Fatalf("wrong credential for viewer %d: %v", user, err)
		}
	}
	deny := func(user int64) {
		t.Helper()
		before := opens
		defer func() {
			if opens != before {
				t.Error("denial counted")
			}
		}()
		if _, err := watching.Open(ctx, deviceID, user); !errors.Is(err, devicewatch.ErrDenied) {
			t.Fatalf("expected denial for viewer %d, got %v", user, err)
		}
	}
	allow(owner)
	allow(guest)
	profile := deviceprofile.NewService(mysqlstore.NewDeviceProfileStore(db))
	for _, raw := range []string{`{"up_video_mt":"h264"}`, `{"watch_lease_v1":false}`, `{"watch_lease_v1":true}`} {
		if err := profile.Report(ctx, deviceID, map[string]json.RawMessage{"stream": json.RawMessage(raw)}); err != nil {
			t.Fatal(err)
		}
		allow(owner)
		allow(guest)
	}
	var count int
	if err := db.Get(&count, `SELECT COUNT(*) FROM device_watch_sessions WHERE device_id=?`, deviceID); err != nil || count != 0 {
		t.Fatalf("watch sessions=%d: %v", count, err)
	}
	for _, id := range []int64{guest, owner} {
		exec(`UPDATE users SET status=0 WHERE id=?`, id)
		deny(guest)
		if id == owner {
			deny(owner)
		} else {
			allow(owner)
		}
		exec(`UPDATE users SET status=1 WHERE id=?`, id)
	}
	exec(`UPDATE device_shares SET binding_revision=0 WHERE id=?`, share)
	deny(guest)
	exec(`UPDATE device_shares SET binding_revision=1 WHERE id=?`, share)
	allow(guest)
	if err := sharing.RevokeShare(ctx, owner, share); err != nil {
		t.Fatal(err)
	}
	deny(guest)
	share = claim()
	allow(guest)
	if err := sharing.LeaveShare(ctx, guest, share); err != nil {
		t.Fatal(err)
	}
	deny(guest)
	claim()
	allow(guest)
	bindings := mysqlstore.NewBindStore(db)
	if err := bindings.CommitUnbind(ctx, deviceID, owner); err != nil {
		t.Fatal(err)
	}
	deny(guest)
	deny(owner)
	if err := db.Get(&count, `SELECT COUNT(*) FROM device_shares WHERE device_id=?`, deviceID); err != nil || count != 0 {
		t.Fatalf("remaining shares=%d: %v", count, err)
	}
	if err := bindings.CommitClaim(ctx, deviceID, model.Fingerprint{}, owner); err != nil {
		t.Fatal(err)
	}
	if c, err := watching.Open(ctx, deviceID, owner); err != nil || !c.IsOwner || c.BindingRevision != 2 {
		t.Fatalf("rebound revision=%d: %v", c.BindingRevision, err)
	}
	deny(guest)
}

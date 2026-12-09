package mysql_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/devicewatch"
	"thing-connect/internal/presence/redisview"
	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestDeviceWatchLeaseIsBoundToOneDeviceConnectionAndShare(t *testing.T) {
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
		exec(`DELETE FROM device_watch_connections WHERE device_id=?`, deviceID)
		exec(`DELETE FROM device_watch_sessions WHERE device_id=?`, deviceID)
		exec(`DELETE FROM device_profile WHERE device_id=?`, deviceID)
		exec(`DELETE FROM device_bind WHERE device_id=?`, deviceID)
		exec(`DELETE FROM device_pool WHERE device_id=?`, deviceID)
		exec(`DELETE FROM users WHERE id IN (?,?)`, owner, guest)
	}()
	sharing, err := deviceshare.New(mysqlstore.NewDeviceShares(db), redisview.DeviceList{Client: rdb}, deviceshare.Policy{InviteTTLMinutes: 15})
	if err != nil {
		t.Fatal(err)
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
		return id
	}
	share := claim()
	watching := devicewatch.New(mysqlstore.NewDeviceWatch(db))
	if legacy, err := watching.Open(ctx, deviceID, owner); err != nil || legacy.Gated || legacy.Grant != "" {
		t.Fatalf("legacy owner: %+v, %v", legacy, err)
	}
	if _, err := watching.Open(ctx, deviceID, guest); !errors.Is(err, devicewatch.ErrDenied) {
		t.Fatalf("legacy guest: %v", err)
	}
	profile := deviceprofile.NewService(mysqlstore.NewDeviceProfileStore(db))
	if err := profile.Report(ctx, deviceID, map[string]json.RawMessage{"stream": json.RawMessage(`{"watch_lease_v1":true,"up_video_mt":"h264","down_audio_mt":"alaw"}`)}); err != nil {
		t.Fatal(err)
	}
	open := func(user int64) string {
		t.Helper()
		c, err := watching.Open(ctx, deviceID, user)
		if err != nil || !c.Gated || len(c.Grant) != base64.RawURLEncoding.EncodedLen(32) {
			t.Fatalf("missing protected credential, error=%v", err)
		}
		return c.Grant
	}
	lease := func(connection, session, grant string, valid bool) devicewatch.Lease {
		t.Helper()
		result, err := watching.Lease(ctx, deviceID, connection, session, grant)
		if valid && (err != nil || result.SessionID == "" || result.LeaseMs != 6000 || !result.Talkback) ||
			!valid && !errors.Is(err, devicewatch.ErrDenied) {
			t.Fatalf("lease validity=%v got %+v, %v", valid, result, err)
		}
		return result
	}
	conn := func(v string) string { return strings.Repeat(v, 32) }
	ownerLease := lease(conn("1"), "", open(owner), true)
	if ownerLease.Role != "owner" {
		t.Fatalf("owner role=%s", ownerLease.Role)
	}

	var wg sync.WaitGroup
	guestGrant := open(guest)
	type result struct {
		Connection string
		Lease      devicewatch.Lease
		Err        error
	}
	results := make(chan result, 2)
	for _, connection := range []string{conn("2"), conn("3")} {
		connection := connection
		wg.Add(1)
		go func() {
			defer wg.Done()
			data, err := watching.Lease(ctx, deviceID, connection, "", guestGrant)
			results <- result{connection, data, err}
		}()
	}
	wg.Wait()
	close(results)
	var winner result
	for res := range results {
		if res.Err == nil {
			if winner.Connection != "" || res.Lease.Role != "guest" || !res.Lease.Talkback {
				t.Fatalf("one approved guest expected, got %+v", res)
			}
			winner = res
		} else if !errors.Is(res.Err, devicewatch.ErrDenied) {
			t.Fatal(res.Err)
		}
	}
	if winner.Connection == "" {
		t.Fatal("neither connection acquired the one-time grant")
	}
	retry := lease(winner.Connection, "", guestGrant, true)
	if retry.SessionID != winner.Lease.SessionID {
		t.Fatal("connection retry changed session ID")
	}
	lease(winner.Connection, "", open(guest), false)
	lease(conn("4"), winner.Lease.SessionID, "", false)
	if _, err := watching.Lease(ctx, "another-device", winner.Connection, winner.Lease.SessionID, ""); !errors.Is(err, devicewatch.ErrDenied) {
		t.Fatalf("cross-device lease renewed: %v", err)
	}
	pending := open(guest)
	if err := sharing.RevokeShare(ctx, owner, share); err != nil {
		t.Fatal(err)
	}
	lease(winner.Connection, winner.Lease.SessionID, "", false)
	lease(conn("5"), "", pending, false)
	lease(conn("1"), ownerLease.SessionID, "", true)
	claim()
	lease(winner.Connection, winner.Lease.SessionID, "", false)
	if err := watching.Finish(ctx, deviceID, winner.Connection, ""); err != nil {
		t.Fatal(err)
	}
	var confirmed bool
	if err := db.Get(&confirmed, `SELECT ended_at IS NOT NULL FROM device_watch_sessions WHERE session_id=?`, winner.Lease.SessionID); err != nil || !confirmed {
		t.Fatalf("lost initial response did not get device confirmation: %v", err)
	}
	late := open(guest)
	if err := watching.Finish(ctx, deviceID, conn("6"), ""); err != nil {
		t.Fatal(err)
	}
	lease(conn("6"), "", late, false)
	newLease := lease(conn("7"), "", late, true)
	exec(`UPDATE device_watch_sessions SET lease_until=CURRENT_TIMESTAMP(6) WHERE session_id=?`, newLease.SessionID)
	lease(conn("7"), newLease.SessionID, "", false)
	lease(conn("7"), "", late, false)
	exec(`UPDATE device_bind SET binding_revision=binding_revision+1 WHERE device_id=?`, deviceID)
	lease(conn("1"), ownerLease.SessionID, "", false)
}

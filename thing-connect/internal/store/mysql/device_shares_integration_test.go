package mysql_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"

	"thing-connect/internal/ai"
	"thing-connect/internal/ai/conversations"
	"thing-connect/internal/devicecard"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/recognition"
	"thing-connect/internal/room"
	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestDeviceShareLifecycle(t *testing.T) {
	ctx := context.Background()
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { _ = db.Close() })
	redis := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = redis.Close() })
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	newUser := func(label string, quota int) int64 {
		t.Helper()
		r, err := db.Exec(`INSERT INTO users(email,password,bind_quota) VALUES(?, 'fake', ?)`, label+"-device-share@fixture.test", quota)
		if err != nil {
			t.Fatal(err)
		}
		id, err := r.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { exec(`DELETE FROM users WHERE id=?`, id) })
		return id
	}
	owner, full, competitor, unrelated := newUser("owner", 8), newUser("full", 0), newUser("competitor", 1), newUser("unrelated", 4)
	exec(`UPDATE users SET email=NULL,phone='+8613900000647' WHERE id=?`, full)
	const device = "DEVICE-SHARE-TEST"
	exec(`INSERT INTO device_pool(device_id,device_key,status) VALUES(?, 'fake', 1)`, device)
	exec(`INSERT INTO device_bind(device_id,device_name,user_id,last_user_id,bind_time) VALUES(?, '共享设备', ?, ?, NOW())`, device, owner, owner)
	t.Cleanup(func() {
		exec(`DELETE FROM device_bind_log WHERE device_id=?`, device)
		exec(`DELETE FROM ai_device_role WHERE device_id=?`, device)
		exec(`DELETE FROM recognition_device WHERE device_id=?`, device)
		exec(`DELETE FROM recognition_outbox WHERE device_id=?`, device)
		exec(`DELETE FROM device_bind WHERE device_id=?`, device)
		exec(`DELETE FROM device_pool WHERE device_id=?`, device)
	})
	if err := redis.Set(ctx, "online:sn_"+device, "1", 0).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = redis.Del(ctx, "online:sn_"+device).Err() })
	service, err := deviceshare.New(mysqlstore.NewDeviceShares(db), redisview.DeviceList{Client: redis}, deviceshare.Policy{InviteTTLMinutes: deviceshare.DefaultMinutes}, testenv.DiscardWatchRevokes{})
	if err != nil {
		t.Fatal(err)
	}
	newInvite := func() deviceshare.Invite {
		t.Helper()
		i, err := service.CreateInvite(ctx, owner, device)
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	checkQuota := func(user int64, want int) {
		t.Helper()
		var quota int
		if err := db.Get(&quota, `SELECT bind_quota FROM users WHERE id=?`, user); err != nil || quota != want {
			t.Fatalf("quota for user %d = %d, error=%v, want %d", user, quota, err, want)
		}
	}
	first := newInvite()
	checkManaged := func(id int64, claimed bool, email string) {
		t.Helper()
		rows, err := service.ManageDevice(ctx, owner, device)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ID == id {
				if row.Claimed != claimed || row.RecipientEmail != email {
					t.Fatalf("management row: got %+v, expected claimed=%v email=%q", row, claimed, email)
				}
				return
			}
		}
		t.Fatalf("missing management row for %d", id)
	}
	checkManaged(first.ID, false, "")
	var now int64
	if err := db.Get(&now, `SELECT UNIX_TIMESTAMP()`); err != nil || first.ExpiresAt-now < 895 || first.ExpiresAt-now > 900 {
		t.Fatalf("default expiration: expires=%d now=%d err=%v", first.ExpiresAt, now, err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(first.Token)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	var stored []byte
	if err := db.Get(&stored, `SELECT token_digest FROM device_shares WHERE id=?`, first.ID); err != nil || string(stored) != string(digest[:]) {
		t.Fatalf("stored invitation did not match the SHA-256 digest: %v", err)
	}
	if _, err := service.CreateInvite(ctx, full, device); !errors.Is(err, deviceshare.ErrForbidden) {
		t.Fatalf("non-owner create: %v", err)
	}
	if _, err := service.ClaimInvite(ctx, owner, first.Token); !errors.Is(err, deviceshare.ErrForbidden) {
		t.Fatalf("owner claim: %v", err)
	}
	for _, user := range []int64{full, competitor} {
		if p, err := service.PreviewInvite(ctx, user, first.Token); err != nil || p.DeviceName != "共享设备" {
			t.Fatalf("preview result %+v, %v", p, err)
		}
	}
	if err := service.UpdatePolicy(deviceshare.Policy{InviteTTLMinutes: 2}); err != nil {
		t.Fatal(err)
	}
	second := newInvite()
	if err := db.Get(&now, `SELECT UNIX_TIMESTAMP()`); err != nil || second.ExpiresAt-now < 115 || second.ExpiresAt-now > 120 {
		t.Fatalf("updated expiration: expires=%d now=%d err=%v", second.ExpiresAt, now, err)
	}
	if preview, err := service.PreviewInvite(ctx, full, first.Token); err != nil || preview.ExpiresAt != first.ExpiresAt {
		t.Fatalf("published policy changed existing invitation: %+v, %v", preview, err)
	}
	expired := newInvite()
	exec(`UPDATE device_shares SET expires_at=UNIX_TIMESTAMP() WHERE id=?`, expired.ID)
	if _, err := service.ClaimInvite(ctx, full, expired.Token); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("expired claim: %v", err)
	}
	if err := service.CancelInvite(ctx, owner, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ClaimInvite(ctx, full, second.Token); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("cancelled claim: %v", err)
	}
	racing := newInvite()
	claimRace := make(chan error, 1)
	go func() {
		_, err := service.ClaimInvite(ctx, unrelated, racing.Token)
		claimRace <- err
	}()
	cancelErr := service.CancelInvite(ctx, owner, racing.ID)
	claimErr := <-claimRace
	switch {
	case cancelErr == nil && errors.Is(claimErr, deviceshare.ErrUnavailable):
		// Cancellation won, and there is no grant to revoke.
	case claimErr == nil && errors.Is(cancelErr, deviceshare.ErrUnavailable):
		checkManaged(racing.ID, true, "unrelated-device-share@fixture.test")
		if err := service.RevokeShare(ctx, owner, racing.ID); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("claim/cancel race: claim=%v, cancel=%v", claimErr, cancelErr)
	}

	var wg sync.WaitGroup
	type claimResult struct {
		user int64
		id   int64
		err  error
	}
	start := make(chan struct{})
	results := make(chan claimResult, 12)
	for i := 0; i < 12; i++ {
		user := full
		if i%2 == 1 {
			user = competitor
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			id, err := service.ClaimInvite(ctx, user, first.Token)
			results <- claimResult{user, id, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	winner, loser, successes := int64(0), int64(0), 0
	for result := range results {
		if result.err == nil {
			if result.id != first.ID || winner != 0 && winner != result.user {
				t.Fatalf("competing claimant obtained another grant: %+v", result)
			}
			winner, successes = result.user, successes+1
		} else {
			if !errors.Is(result.err, deviceshare.ErrUnavailable) {
				t.Fatalf("claim error: %v", result.err)
			}
			loser = result.user
		}
	}
	if successes != 6 || winner == 0 || loser == 0 || loser == winner {
		t.Fatalf("one account should win its six attempts: winner=%d loser=%d successful=%d", winner, loser, successes)
	}
	winnerEmail := ""
	if winner == competitor {
		winnerEmail = "competitor-device-share@fixture.test"
	}
	checkManaged(first.ID, true, winnerEmail)
	checkQuota(full, 0)
	checkQuota(competitor, 1)
	checkQuota(owner, 8)
	owned := mysqlstore.NewUserStore(db)
	if rows, err := owned.GetDeviceList(ctx, winner); err != nil || len(rows) != 0 {
		t.Fatalf("shared device in the binding directory: %+v, %v", rows, err)
	}
	if rows, err := service.ReceivedDevices(ctx, winner); err != nil || len(rows) != 1 || rows[0].DeviceID != device || !rows[0].Online {
		t.Fatalf("recipient directory: %+v, %v", rows, err)
	}
	if rows, err := service.ReceivedDevices(ctx, unrelated); err != nil || len(rows) != 0 {
		t.Fatalf("unrelated account can see grant: %+v, %v", rows, err)
	}
	if _, err := service.CreateInvite(ctx, winner, device); !errors.Is(err, deviceshare.ErrForbidden) {
		t.Fatalf("guest invite creation: %v", err)
	}
	if _, err := service.ManageDevice(ctx, winner, device); !errors.Is(err, deviceshare.ErrForbidden) {
		t.Fatalf("guest management list: %v", err)
	}
	if err := service.RevokeShare(ctx, winner, first.ID); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("guest revoked an owner grant: %v", err)
	}
	guestCancelTarget := newInvite()
	if err := service.CancelInvite(ctx, winner, guestCancelTarget.ID); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("guest cancel invite: %v", err)
	}
	checkManaged(guestCancelTarget.ID, false, "")
	if err := service.CancelInvite(ctx, owner, guestCancelTarget.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := owned.UpdateDeviceName(ctx, winner, device, "访客命名"); err != nil || !ok {
		t.Fatalf("delegate rename: %v %v", ok, err)
	}
	recognitionStore := mysqlstore.NewRecognitionStore(db)
	actor := recognition.Actor{UserID: winner}
	recognitionState, err := recognitionStore.State(ctx, actor, device)
	if err != nil {
		t.Fatalf("delegate recognition settings: %v", err)
	}
	saved, err := recognitionStore.SetSelection(ctx, actor, device, false, nil, recognitionState.Policy.Revision)
	if err != nil || saved.Policy.Revision != recognitionState.Policy.Revision+1 {
		t.Fatalf("delegate recognition change: %+v %v", saved, err)
	}
	access := mysqlstore.NewDeviceAccess(db)
	checkBinding := func(id string, user int64, wantBound, wantOwner bool) {
		t.Helper()
		if bound, err := access.IsDeviceBound(ctx, id); err != nil || bound != wantBound {
			t.Fatalf("IsDeviceBound(%q) = %v, %v, want %v", id, bound, err, wantBound)
		}
		if owns, err := access.IsDeviceOwner(ctx, id, user); err != nil || owns != wantOwner {
			t.Fatalf("IsDeviceOwner(%q, %d) = %v, %v, want %v", id, user, owns, err, wantOwner)
		}
	}
	checkBinding(device, owner, true, true)
	checkBinding(device, winner, true, false)
	checkBinding("MISSING-SHARE-TEST", owner, false, false)
	exec(`INSERT INTO ai_device_role(device_id,user_id,role_id,binding_revision)
		SELECT device_id,user_id,'role-fixture',binding_revision FROM device_bind WHERE device_id=?`, device)
	summary := ai.NewDeviceRoleSummary(access)
	exec(`INSERT INTO ai_user_role(user_id,role_id) VALUES(?, 'role-fixture')`, owner)
	t.Cleanup(func() { exec(`DELETE FROM ai_user_role WHERE user_id=? AND role_id='role-fixture'`, owner) })
	cards := []devicecard.Device{{ID: device, Share: strconv.FormatInt(first.ID, 10)}, {ID: "missing"}}
	rec := recognition.New(recognitionStore, nil, recognition.DefaultConfig())
	got, err := rec.Cards(ctx, actor, cards)
	if err != nil || len(got) != 1 || got[0].Enabled != saved.Policy.Enabled {
		t.Fatal(got, err)
	}
	names, err := summary.Cards(ctx, winner, cards, "", func(_ context.Context, ids []string) map[string]string {
		if len(ids) != 1 || ids[0] != "role-fixture" {
			t.Fatal(ids)
		}
		return map[string]string{"role-fixture": "visible"}
	}, func() bool { return true })
	if err != nil || len(names) != 1 || names[0].Name != "visible" {
		t.Fatal(names, err)
	}
	readRoleName := func(_ context.Context, roleID string) (string, error) {
		if roleID != "role-fixture" {
			t.Fatalf("role ID = %q, want the current binding's role", roleID)
		}
		return "本机助理", nil
	}
	if name, err := summary.Name(ctx, device, winner, "", readRoleName); err != nil || name != "本机助理" {
		t.Fatalf("delegate role name: %q %v", name, err)
	}
	if _, err := summary.Name(ctx, device, unrelated, "", readRoleName); !errors.Is(err, ai.ErrRoleForbidden) {
		t.Fatalf("unrelated account may read the role name: %v", err)
	}
	roleBindings := mysqlstore.NewRoleBindingStore(db)
	const fallback = "role-default-fixture"
	visible, err := summary.Choices(ctx, device, winner, fallback, readRoleName)
	if err != nil || visible.Assigned != "本机助理" || visible.Default != "" || visible.UsingDefault {
		t.Fatalf("guest must see only the assigned role: %+v, %v", visible, err)
	}
	// Existing selections from older clients stay in effect until the owner sets a role.
	exec(`UPDATE ai_device_role SET use_default=TRUE WHERE device_id=?`, device)
	visible, err = summary.Choices(ctx, device, winner, fallback, func(_ context.Context, roleID string) (string, error) {
		if roleID != fallback {
			t.Fatalf("legacy default selection resolved role ID %q", roleID)
		}
		return "默认小钛", nil
	})
	if err != nil || visible.Assigned != "" || visible.Default != "默认小钛" || !visible.UsingDefault {
		t.Fatalf("guest must see only the default role: %+v, %v", visible, err)
	}
	if err := roleBindings.SetDeviceRole(ctx, device, "role-fixture", owner); err != nil {
		t.Fatal(err)
	}
	if role, err := roleBindings.GetDeviceRole(ctx, device); err != nil || role != "role-fixture" {
		t.Fatalf("owner must still be able to set the configured role: %q, %v", role, err)
	}
	history := conversations.New(access, func() conversations.Cloud { return deviceShareConversationCloud{device: device} }, "device-share-history-test-secret")
	page, err := history.List(ctx, winner, device, 1, 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("delegate conversation history: %+v %v", page, err)
	}
	entry := page.Items[0]
	if _, err := history.Detail(ctx, winner, device, entry.ID, entry.Reference); err != nil {
		t.Fatalf("delegate conversation detail: %v", err)
	}
	if err := history.Delete(ctx, winner, device, entry.ID, entry.Reference); !errors.Is(err, conversations.ErrForbidden) {
		t.Fatalf("guest conversation delete: %v", err)
	}
	rooms, err := room.New(mysqlstore.NewRoomStore(db), roomTokenStub{}, roomSignalsStub{},
		[]byte(strings.Repeat("p", 32)), room.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	assignment, err := rooms.Change(ctx, room.Operation{DeviceID: device, UserID: winner, Kind: "create"})
	if err != nil || assignment.Owner != owner || assignment.RoomID == "" {
		t.Fatalf("delegated room assignment must stay under the binding owner: %+v %v", assignment, err)
	}
	t.Cleanup(func() {
		exec(`DELETE FROM call_outbox WHERE device_id=?`, device)
		exec(`DELETE FROM call_leases WHERE device_id=?`, device)
		exec(`DELETE FROM call_assignments WHERE device_id=?`, device)
		exec(`DELETE FROM call_room_codes WHERE room_id=?`, assignment.RoomID)
		exec(`DELETE FROM call_rooms WHERE room_id=?`, assignment.RoomID)
	})
	if current, err := rooms.Current(ctx, device, winner); err != nil || current.RoomID != assignment.RoomID {
		t.Fatalf("shared room not readable: %+v %v", current, err)
	}
	if err := service.RevokeShare(ctx, loser, first.ID); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("unrelated revoke: %v", err)
	}
	if _, err := summary.Name(ctx, device, winner, "", func(ctx context.Context, role string) (string, error) {
		if err := service.RevokeShare(ctx, owner, first.ID); err != nil {
			return "", err
		}
		return readRoleName(ctx, role)
	}); !errors.Is(err, ai.ErrRoleForbidden) {
		t.Fatalf("role name was released after concurrent revoke: %v", err)
	}
	if got, err = rec.Cards(ctx, actor, cards); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	if _, err := summary.Choices(ctx, device, winner, fallback, readRoleName); !errors.Is(err, ai.ErrRoleForbidden) {
		t.Fatalf("revoked role names remain readable: %v", err)
	}
	if _, err := service.ClaimInvite(ctx, winner, first.Token); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("revoked invitation could be replayed: %v", err)
	}
	if ok, err := owned.UpdateDeviceName(ctx, winner, device, "仍可写"); err != nil || ok {
		t.Fatalf("revoked rename: %v %v", ok, err)
	}
	checkBinding(device, winner, true, false)
	if allowed, err := access.CanOperateDevice(ctx, device, winner); err != nil || allowed {
		t.Fatalf("revoked device authorization: %v %v", allowed, err)
	}
	if _, err := recognitionStore.SetSelection(ctx, actor, device, false, nil, saved.Policy.Revision); !errors.Is(err, recognition.ErrForbidden) {
		t.Fatalf("revoked recognition changes: %v", err)
	}
	if _, err := history.Detail(ctx, winner, device, entry.ID, entry.Reference); !errors.Is(err, conversations.ErrForbidden) {
		t.Fatalf("previously issued conversation reference after revocation: %v", err)
	}
	if _, err := rooms.Current(ctx, device, winner); !errors.Is(err, room.ErrForbidden) {
		t.Fatalf("revoked room read: %v", err)
	}
	if _, err := rooms.Change(ctx, room.Operation{DeviceID: device, UserID: winner, Kind: "leave", RoomID: assignment.RoomID, Version: assignment.Version}); !errors.Is(err, room.ErrForbidden) {
		t.Fatalf("revoked room management: %v", err)
	}
	if current, err := rooms.Current(ctx, device, owner); err != nil || current.RoomID != assignment.RoomID {
		t.Fatalf("owner lost the device room: %+v %v", current, err)
	}

	fullInvite := newInvite()
	if id, err := service.ClaimInvite(ctx, full, fullInvite.Token); err != nil || id != fullInvite.ID {
		t.Fatalf("zero quota account claim: %d %v", id, err)
	}
	checkManaged(fullInvite.ID, true, "")
	// Replace the grant while the name lookup is in flight. The same account
	// can still read this device, but the old card must not receive the name.
	oldGrant := []devicecard.Device{{ID: device, Share: strconv.FormatInt(fullInvite.ID, 10)}}
	previous := fullInvite
	names, err = summary.Cards(ctx, full, oldGrant, fallback, func(ctx context.Context, ids []string) map[string]string {
		if e := service.RevokeShare(ctx, owner, previous.ID); e != nil {
			t.Fatal(e)
		}
		fullInvite = newInvite()
		if _, e := service.ClaimInvite(ctx, full, fullInvite.Token); e != nil {
			t.Fatal(e)
		}
		return map[string]string{ids[0]: "stale"}
	}, func() bool { return true })
	if err != nil || len(names) != 0 || previous.ID == fullInvite.ID {
		t.Fatal(names, err)
	}
	if got, err = rec.Cards(ctx, recognition.Actor{UserID: full}, oldGrant); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	checkQuota(full, 0)
	if err := service.LeaveShare(ctx, unrelated, fullInvite.ID); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("other recipient removal: %v", err)
	}
	if err := service.LeaveShare(ctx, full, fullInvite.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ClaimInvite(ctx, full, fullInvite.Token); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("removed invitation replay: %v", err)
	}
	stale, pending := newInvite(), newInvite()
	if _, err := service.ClaimInvite(ctx, full, stale.Token); err != nil {
		t.Fatal(err)
	}
	disabledShare := stale.ID
	const roomApp = "device-share-lifecycle"
	track := func(room string, shareID int64) {
		exec(`INSERT INTO voip_shared_rooms(wx_app_id,room_id,device_id,wx_open_id,share_id,next_cancel_at)
			VALUES(?,?,?,?,?,CURRENT_TIMESTAMP(6))`, roomApp, room, device, "fixture", shareID)
	}
	track("disabled", disabledShare)
	t.Cleanup(func() {
		exec(`DELETE FROM voip_shared_rooms WHERE wx_app_id=?`, roomApp)
		exec(`DELETE FROM device_share_invalidations WHERE share_id IN (?,?)`, disabledShare, pending.ID)
	})
	checkInvalidated := func(shareID int64) {
		t.Helper()
		var age int
		if err := db.Get(&age, `SELECT TIMESTAMPDIFF(SECOND,invalidated_at,CURRENT_TIMESTAMP(6))
			FROM device_share_invalidations WHERE share_id=?`, shareID); err != nil || age < 0 || age > 5 {
			t.Fatalf("missing fresh invalidation for %d: age %d, %v", shareID, age, err)
		}
	}
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET status=0 WHERE id=?`, full); err != nil {
		t.Fatal(err)
	}
	if _, err := mysqlstore.InvalidateDeviceSharesForUserTx(ctx, tx, full); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	checkInvalidated(disabledShare)
	exec(`UPDATE users SET status=1 WHERE id=?`, full)
	if _, err := service.ClaimInvite(ctx, full, stale.Token); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("re-enabled account regained its grant: %v", err)
	}
	if _, err := service.ClaimInvite(ctx, competitor, pending.Token); err != nil {
		t.Fatal(err)
	}
	checkManaged(pending.ID, true, "competitor-device-share@fixture.test")
	track("unbind", pending.ID)
	stale = newInvite()
	if err := mysqlstore.NewBindStore(db).CommitUnbind(ctx, device, owner); err != nil {
		t.Fatal(err)
	}
	checkInvalidated(pending.ID)
	checkBinding(device, owner, false, false)
	checkBinding(device, 0, false, false)
	checkQuota(owner, 9)
	checkQuota(competitor, 1)
	exec(`UPDATE device_bind SET user_id=? WHERE device_id=?`, unrelated, device)
	if _, err := service.ClaimInvite(ctx, full, stale.Token); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("transfer revived invitation: %v", err)
	}
	if rows, err := service.ReceivedDevices(ctx, competitor); err != nil || len(rows) != 0 {
		t.Fatalf("transfer revived grant: %+v, %v", rows, err)
	}
	fresh, err := service.CreateInvite(ctx, unrelated, device)
	if err != nil {
		t.Fatal(err)
	}
	exec(`DELETE FROM device_pool WHERE device_id=?`, device)
	if _, err := service.ClaimInvite(ctx, full, fresh.Token); !errors.Is(err, deviceshare.ErrUnavailable) {
		t.Fatalf("pool deletion retained invitation: %v", err)
	}
}

type deviceShareConversationCloud struct{ device string }

func (c deviceShareConversationCloud) Scope() string { return "device-share-qa" }

func (c deviceShareConversationCloud) ListConversations(context.Context, string, int, int) ([]conversations.Entry, error) {
	return []conversations.Entry{{ID: "demo-conversation", DeviceID: c.device}}, nil
}

func (c deviceShareConversationCloud) ConversationDetail(context.Context, string) ([]conversations.Message, error) {
	return []conversations.Message{{Content: "示例会话"}}, nil
}

func (c deviceShareConversationCloud) DeleteConversation(context.Context, string) error { return nil }

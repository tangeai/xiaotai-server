package mysql_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/voip"
)

func TestVoipCancellationScheduleLegacyRooms(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	app := fmt.Sprintf("wx_schedule_%d", time.Now().UnixNano())
	device, _ := seedPool(t, db)
	share := time.Now().UnixNano()
	legacy := mysqlstore.NewVoipSharedRooms(db)
	schedule := mysqlstore.NewVoipCancelSchedule(db)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = db.Exec("DELETE FROM voip_shared_rooms WHERE wx_app_id=?", app)
		_, _ = db.Exec("DELETE FROM device_share_invalidations WHERE share_id=?", share)
	})
	exec(`INSERT INTO device_share_invalidations(share_id,invalidated_at)
		VALUES (?,TIMESTAMPADD(HOUR,-1,CURRENT_TIMESTAMP(6)))`, share)
	// Compare like-for-like session timestamps, including when loc differs from MySQL.
	var invalidated time.Time
	if err := db.Get(&invalidated, "SELECT invalidated_at FROM device_share_invalidations WHERE share_id=?", share); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second"} {
		exec(`INSERT INTO voip_shared_rooms(wx_app_id,room_id,device_id,wx_open_id,share_id,created_at,
			cancel_pending_since,next_cancel_at,attempts)
			VALUES(?,?,?,?,?,TIMESTAMPADD(HOUR,-2,CURRENT_TIMESTAMP(6)),CURRENT_TIMESTAMP(6),CURRENT_TIMESTAMP(6),17)`, app, id, device, "visitor", share)
	}
	if err := schedule.MaterializeCancellation(ctx); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE voip_shared_rooms SET cancel_due_at=CURRENT_TIMESTAMP(6) WHERE wx_app_id=?`, app)

	var seen sync.Map
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rooms, err := schedule.ClaimCancellation(ctx)
			if err != nil {
				t.Error(err)
			}
			for _, room := range rooms {
				if room.AppID != app {
					continue
				}
				if _, duplicate := seen.LoadOrStore(room.RoomID, room); duplicate {
					t.Errorf("room %q claimed twice", room.RoomID)
				}
			}
		}()
	}
	wg.Wait()
	firstValue, firstOK := seen.Load("first")
	secondValue, secondOK := seen.Load("second")
	if !firstOK || !secondOK {
		t.Fatalf("both rooms must be claimed, got first=%t second=%t", firstOK, secondOK)
	}
	first, second := firstValue.(voip.CancelRoom), secondValue.(voip.CancelRoom)
	if first.Dispatches != 0 || second.Dispatches != 0 || !first.PendingSince.Equal(invalidated) || !second.PendingSince.Equal(invalidated) {
		t.Fatalf("legacy attempts or invalidation timestamp were not preserved correctly: %+v %+v", first, second)
	}
	if err := legacy.ConfirmEnded(ctx, "incorrect-device", app, first.RoomID); err != nil {
		t.Fatal(err)
	}
	if err := legacy.ConfirmEnded(ctx, device, app, first.RoomID); err != nil {
		t.Fatal(err)
	}
	progress := voip.CancelProgress{State: "dispatching", Delay: time.Hour, BrokerOK: true, UnlinkedACK: true}
	if applied, err := schedule.FinishCancellation(ctx, first, progress); err != nil || applied {
		t.Fatalf("completion after device confirmation applied=%t err=%v", applied, err)
	}
	exec(`UPDATE voip_shared_rooms SET cancel_due_at=CURRENT_TIMESTAMP(6) WHERE wx_app_id=? AND room_id=?`, app, second.RoomID)
	claimed, err := schedule.ClaimCancellation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var current voip.CancelRoom
	for _, room := range claimed {
		if room.AppID == app && room.RoomID == second.RoomID {
			current = room
		}
	}
	if current.Lease.IsZero() || current.Lease.Equal(second.Lease) {
		t.Fatalf("lease takeover missing: old=%v new=%v", second.Lease, current.Lease)
	}
	if applied, err := schedule.FinishCancellation(ctx, second, progress); err != nil || applied {
		t.Fatalf("stale lease completion applied=%t err=%v", applied, err)
	}
	if applied, err := schedule.FinishCancellation(ctx, current, progress); err != nil || !applied {
		t.Fatalf("current lease completion applied=%t err=%v", applied, err)
	}
	read := func(room string) (end, closed sql.NullTime, count int) {
		t.Helper()
		err := db.QueryRow(`SELECT ended_at,tracking_closed_at,dispatches FROM voip_shared_rooms
			WHERE wx_app_id=? AND room_id=?`, app, room).Scan(&end, &closed, &count)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if end, closed, count := read(second.RoomID); end.Valid || closed.Valid || count != 1 {
		t.Fatalf("unlinked ACK changed room evidence: ended=%v closed=%v dispatches=%d", end, closed, count)
	}

	// Turning off V2 leaves open legacy work available without a repair script.
	if rooms, err := legacy.ClaimRevokedRooms(ctx); err != nil {
		t.Fatal(err)
	} else {
		found := false
		for _, room := range rooms {
			found = found || room == second.SharedRoom
		}
		if !found {
			t.Fatalf("rollback could not claim open room: %+v", rooms)
		}
	}
	exec(`UPDATE voip_shared_rooms SET created_at=TIMESTAMPADD(HOUR,-25,CURRENT_TIMESTAMP(6))
		WHERE wx_app_id=? AND room_id=?`, app, second.RoomID)
	if _, err := schedule.ExpireCancellation(ctx); err != nil {
		t.Fatal(err)
	}
	if end, closed, _ := read(second.RoomID); end.Valid || !closed.Valid {
		t.Fatalf("tracking expiry claimed a media end: ended=%v closed=%v", end, closed)
	}
	if err := legacy.ConfirmEnded(ctx, device, app, second.RoomID); err != nil {
		t.Fatal(err)
	}
	end, _, _ := read(second.RoomID)
	if err := legacy.ConfirmEnded(ctx, device, app, second.RoomID); err != nil {
		t.Fatal(err)
	}
	if repeated, _, _ := read(second.RoomID); !end.Valid || repeated != end {
		t.Fatalf("late device receipt not idempotent: %v -> %v", end, repeated)
	}
	risk, err := schedule.CancellationRisk(ctx)
	if err != nil || risk["voip_share_cancel_late_ack_retained"] < 1 {
		t.Fatalf("late receipt was missing from risk sample, err=%v sample=%v", err, risk)
	}
	exec(`UPDATE voip_shared_rooms SET tracking_closed_at=TIMESTAMPADD(DAY,-31,CURRENT_TIMESTAMP(6))
		WHERE wx_app_id=? AND room_id=?`, app, second.RoomID)
	if _, err := schedule.PruneCancellation(ctx); err != nil {
		t.Fatal(err)
	}
	read(second.RoomID) // Retention now runs from the late receipt.
	exec(`UPDATE voip_shared_rooms SET ended_at=TIMESTAMPADD(DAY,-31,CURRENT_TIMESTAMP(6))
		WHERE wx_app_id=? AND room_id=?`, app, second.RoomID)
	if _, err := schedule.PruneCancellation(ctx); err != nil {
		t.Fatal(err)
	}
	var retained bool
	if err := db.Get(&retained, `SELECT EXISTS(SELECT 1 FROM voip_shared_rooms WHERE wx_app_id=? AND room_id=?)`, app, second.RoomID); err != nil || retained {
		t.Fatalf("old receipt retained=%t err=%v", retained, err)
	}
}

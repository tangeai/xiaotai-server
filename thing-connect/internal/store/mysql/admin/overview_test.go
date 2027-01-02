package adminmysql

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"thing-connect/internal/admin"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/tz"
)

// Compare grouped rows and the separate presence IDs to the per-device query
// still used by the daily hardware archive.
func checkHardwareGroups(t *testing.T, db *sqlx.DB, v admin.OverviewSnapshot) map[string]admin.OverviewDevice {
	t.Helper()
	rows, err := db.Query(hardwareQuery)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	devices := map[string]admin.OverviewDevice{}
	want := map[[4]string][2]int{}
	for rows.Next() {
		var d admin.OverviewDevice
		if err := rows.Scan(&d.ID, &d.Board, &d.Chip, &d.Firmware, &d.Status, &d.Latest); err != nil {
			t.Fatal(err)
		}
		devices[d.ID] = d
		key := [4]string{d.Board, d.Chip, d.Firmware, d.Status}
		counts := want[key]
		counts[0]++
		if d.Latest {
			counts[1]++
		}
		want[key] = counts
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	got := map[[4]string][2]int{}
	for _, g := range v.Groups {
		got[[4]string{g.Board, g.Chip, g.Firmware, g.Status}] = [2]int{g.Count, g.Latest}
	}
	if len(v.Groups) != len(want) || !reflect.DeepEqual(got, want) {
		t.Fatalf("groups %v want %v", got, want)
	}
	ids := slices.Clone(v.DeviceIDs)
	slices.Sort(ids)
	if len(ids) != len(devices) || len(slices.Compact(ids)) != len(devices) {
		t.Fatal("presence ID count mismatch")
	}
	for _, id := range ids {
		if _, ok := devices[id]; !ok {
			t.Fatal("unexpected presence ID")
		}
	}
	return devices
}

func TestOverviewHardwareGroups(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	check := func() admin.OverviewSummary {
		t.Helper()
		store := NewOverview(db)
		now := time.Now()
		v, err := store.Snapshot(ctx, tz.StartOfBeijingWeek(now), now)
		if err != nil {
			t.Fatal(err)
		}
		checkHardwareGroups(t, db, v)
		t.Logf("%d device IDs, %d hardware groups", len(v.DeviceIDs), len(v.Groups))
		summary, err := admin.NewOverviewService(store, reportPresence{}, rollupLocator(false)).Summary(ctx, false)
		if err != nil || summary.Bound != len(v.DeviceIDs) {
			t.Fatal(summary, err)
		}
		return summary
	}
	before := check()
	if before.Bound == 0 && (before.Hardware.OTA.Coverage != nil || before.Hardware.Boards == nil || len(before.Hardware.Boards) != 0) {
		t.Fatal(before.Hardware)
	}
	defer db.Exec("DELETE FROM device_bind WHERE device_id LIKE 'groups186-%'")
	defer db.Exec("DELETE FROM device_ota_state WHERE device_id LIKE 'groups186-%'")
	db.MustExec(`INSERT INTO device_bind(device_id,user_id) VALUES
 ('groups186-a',1),('groups186-b',1),('groups186-c',2),('groups186-d',2),('groups186-e',2),('groups186-f',2),('groups186-g',0)`)
	db.MustExec(`INSERT INTO device_ota_state(device_id,board_model,chip_model,current_version,status) VALUES
 ('groups186-a','board186','chip186','V186','failed'),
 ('groups186-b','board186','chip186','V186','failed'),
 ('groups186-c','board186','chip186','v186','failed'),
 ('groups186-d','board186','chip186','V186','FAILED'),
 ('groups186-e','other186','CHIP186','v186','verifying')`)
	after := check()
	hw := after.Hardware
	if after.Bound != before.Bound+6 || hw.OTA.Failed != before.Hardware.OTA.Failed+3 || hw.OTA.Progress != before.Hardware.OTA.Progress+1 {
		t.Fatal(after)
	}
	for _, tc := range []struct {
		items []admin.Breakdown
		name  string
		count int
	}{{hw.Boards, "BOARD186", 4}, {hw.Boards, "OTHER186", 1}, {hw.Chips, "CHIP186", 5}, {hw.Firmware, "V186", 3}, {hw.Firmware, "v186", 2}} {
		if !slices.ContainsFunc(tc.items, func(b admin.Breakdown) bool {
			return b.Name == tc.name && b.Count == tc.count && b.Share != nil && *b.Share == float64(b.Count)/float64(after.Bound)
		}) {
			t.Fatal(tc)
		}
	}
}

func TestOverviewBoundaries(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { db.Close() })
	verifyOverview(t, db)
}

func TestOverviewCrossTimezoneTopologies(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	for _, zone := range []string{"+00:00", "+08:00"} {
		for _, loc := range []*time.Location{time.UTC, tz.Beijing} {
			t.Run(zone+"/"+loc.String(), func(t *testing.T) {
				dsn, err := driver.ParseDSN(cfg.Database.DSN)
				if err != nil {
					t.Fatal(err)
				}
				dsn.Loc = loc
				if dsn.Params == nil {
					dsn.Params = make(map[string]string)
				}
				dsn.Params["time_zone"] = "'" + zone + "'"
				config := cfg.Database
				config.DSN = dsn.FormatDSN()
				db := testenv.OpenDatabaseOrSkip(t, config)
				t.Cleanup(func() { db.Close() })
				verifyOverview(t, db)
				now := time.Now()
				for i, delta := range []time.Duration{-time.Minute, time.Minute} {
					id := fmt.Sprintf("overview175-%d", i)
					if _, err := db.Exec("UPDATE call_rooms SET status='empty_grace',empty_deadline=? WHERE room_id=?", now.Add(delta), id); err != nil {
						t.Fatal(err)
					}
				}
				check := func() {
					ids, err := mysql.NewRoomStore(db).DueRooms(context.Background(), 1000)
					if err != nil || !slices.Contains(ids, "overview175-0") || slices.Contains(ids, "overview175-1") {
						t.Fatal(ids, err)
					}
				}
				check()
				t.Cleanup(func() { db.Exec("DELETE FROM call_leases WHERE device_id LIKE 'overview175-%'") })
				if _, err := db.Exec("INSERT INTO call_leases(device_id,room_id,session_id,assignment_version,state,expires_at) SELECT room_id,room_id,'test',1,'joined',empty_deadline FROM call_rooms WHERE room_id LIKE 'overview175-%'"); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec("UPDATE call_rooms SET status='active',empty_deadline=NULL WHERE room_id LIKE 'overview175-%'"); err != nil {
					t.Fatal(err)
				}
				check()
			})
		}
	}
}

func verifyOverview(t *testing.T, db *sqlx.DB) {
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var offset int
	if err := db.Get(&offset, "SELECT TIMESTAMPDIFF(SECOND,UTC_TIMESTAMP(),NOW())"); err != nil {
		t.Fatal(err)
	}
	stamp := func(t time.Time) string { return t.In(time.FixedZone("db", offset)).Format(time.DateTime) }
	bj := tz.Beijing
	at := time.Date(2037, 2, 2, 0, 0, 0, 0, bj)
	before := at.Add(-time.Second)
	store := NewOverview(db)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{"device_bind_log", "device_profile", "device_ota_state", "device_bind", "device_connection", "recognition_task", "push_delivery"} {
			db.Exec("DELETE FROM " + table + " WHERE device_id LIKE 'overview175-%'")
		}
		db.Exec("DELETE FROM call_rooms WHERE room_id LIKE 'overview175-%'")
		db.Exec("DELETE FROM feature_usage_daily WHERE stat_date IN ('2037-02-01','2037-02-02') AND feature_key IN ('ai_talk','voip_call')")
		db.Exec("DELETE FROM admin_stats_daily_feature_usage WHERE stat_date='2037-02-02' AND feature_key IN ('ai_talk','voip_call','device_call')")
		db.Exec("DELETE FROM sms_delivery_log WHERE reason='overview175'")
		db.Exec("DELETE FROM user_connection WHERE user_id IN (SELECT id FROM users WHERE email LIKE 'overview175-%')")
		db.Exec("DELETE FROM users WHERE email LIKE 'overview175-%'")
		db.Exec("DELETE FROM board_resources WHERE id='overview175'")
		db.Exec("DELETE FROM ota_firmware_releases WHERE id='overview175'")
	})
	exec("INSERT INTO board_resources(id,vendor,name,model,chip,summary,capabilities,adaptation_status,image_url,detail_slug) VALUES('overview175','','','Board175','chip','',JSON_OBJECT(),'','','overview175')")
	exec("INSERT INTO ota_firmware_releases(id,board_id,board_model,chip_model,version,download_url,file_size,sha256,signature,changelog,allowlist_device_ids,publish_status,published_at) VALUES('overview175','overview175','Board175','chip','1.0.0','',0,'','','',JSON_ARRAY(),'published',NOW())")
	exec("INSERT INTO device_profile(device_id,profile) VALUES('overview175-0',JSON_OBJECT('hardware',JSON_OBJECT('board_model',' board175 ')))")
	exec("INSERT INTO device_ota_state(device_id,board_model,target_release_id,current_version,current_build_number,status) VALUES('overview175-0','wrong',NULL,'1.0.0',1,'failed'),('overview175-1','other',NULL,'',1,'downloading'),('overview175-2','','overview175','',1,'idle')")
	for i, ts := range []time.Time{before, at} {
		id := fmt.Sprintf("overview175-%d", i)
		exec("INSERT INTO users(email,password,created_at) VALUES(?,'',?)", id+"@example.invalid", stamp(ts))
		exec("INSERT INTO user_connection(user_id,registration_ip,last_login_at) SELECT id,'8.8.8.8',? FROM users WHERE email=?", ts, id+"@example.invalid")
		exec("INSERT INTO call_rooms(room_id,room_code,owner_user_id,status,participant_limit,created_at) VALUES(?,'123456',1,'closed',5,?)", id, ts)
		exec("INSERT INTO recognition_task(device_id,request_id,bind_id,fingerprint,config_revision,month,units,charged,status,snapshot,created_at) VALUES(?,'a','','',1,'2037-02',1,TRUE,'done',JSON_OBJECT(),?),(?,'b','','',1,'2037-02',1,FALSE,'discarded',JSON_OBJECT(),?)", id, utcDate(ts), id, utcDate(ts))
	}
	for i := 0; i < 4; i++ {
		id := fmt.Sprintf("overview175-%d", i)
		exec("INSERT INTO device_bind(device_id,user_id,bind_time) VALUES(?,1,?)", id, stamp(at))
		exec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES(?,1,1,?)", id, stamp(before))
	}
	exec("INSERT INTO device_connection(device_id,last_online_ip,last_online_at) VALUES('overview175-0','8.8.8.8',?)", at)
	exec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES('overview175-dirty',1,2,?),('overview175-0',1,2,?),('overview175-0',1,1,?)", stamp(at), stamp(at), stamp(at))
	for i, status := range []string{"accepted", "failed", "expired", "unknown", "unsubscribed", "cancelled", "queued"} {
		exec("INSERT INTO push_delivery(event_id,user_id,device_id,device_name,bind_id,event_type,generation,template_id,grant_id,occurred_at,reference_id,started_at,status,next_at) VALUES(?,175,'overview175-0','','','','','','',NOW(),?,?,?,NOW())", 17500+i, fmt.Sprintf("overview175-%d", i), utcDate(at), status)
	}
	for _, status := range []string{"accepted", "rejected", "unconfirmed", "not_sent"} {
		exec("INSERT INTO sms_delivery_log(requested_at_ms,phone_mask,purpose,status,reason) VALUES(?,'','',?,'overview175')", at.UnixMilli(), status)
	}
	exec("INSERT INTO feature_usage_daily(stat_date,feature_key,usage_count) VALUES ('2037-02-02','ai_talk',99),('2037-02-02','voip_call',4),('2037-02-01','ai_talk',3)")
	exec("INSERT INTO admin_stats_daily_feature_usage(stat_date,feature_key,dim_key,dim_val,usage_count) VALUES ('2037-02-02','ai_talk','','',6),('2037-02-02','voip_call','direction','inbound',9),('2037-02-02','device_call','','',2)")
	now := at.Add(8*time.Hour - time.Second)
	cutoff := now.Add(-24 * time.Hour)
	for _, ts := range []time.Time{cutoff.Add(-time.Second), cutoff} {
		exec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES('overview175-old',1,1,?),('overview175-old',1,2,?)", stamp(ts), stamp(ts))
	}
	snapshot, err := store.Snapshot(ctx, at, now)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Active != 1 || snapshot.Logins != 2 || snapshot.Pulse.Binds24H != 6 || snapshot.Pulse.Unbinds24H != 3 || snapshot.PushOK != 1 || snapshot.PushTotal != 5 || snapshot.SMSOK != 1 || snapshot.SMSTotal != 3 || snapshot.New != 1 || snapshot.Binds != 1 || snapshot.Unbinds != 2 {
		t.Fatalf("snapshot %+v", snapshot)
	}
	got := map[string]string{}
	for _, d := range checkHardwareGroups(t, db, snapshot) {
		got[d.ID] = d.Board
		if d.ID == "overview175-0" && !d.Latest {
			t.Errorf("latest %+v", d)
		}
	}
	if got["overview175-0"] != "Board175" || got["overview175-1"] != "OTHER" || got["overview175-2"] != "Board175" || got["overview175-3"] != "" {
		t.Fatal(got)
	}
	rows, err := store.Locations(ctx, at, at.Add(time.Hour))
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, r := range rows {
		if r.IP == "8.8.8.8" && (r.Users != 1 || r.Devices != 1) {
			t.Fatal(r)
		}
	}
	weekly := weeklyReport(t, db, at, at.AddDate(0, 0, 1), false)
	w := weekly.Weeks[0]
	if w.PushOK == nil || *w.PushOK != 1 || *w.PushTotal != 5 || w.SMSOK != 1 || w.SMSTotal != 3 || weekly.Since == nil || weekly.Totals != (admin.UsageCounts{AI: 6, VoIP: 4, Recognition: 1, Call: 2, Rooms: 1}) {
		t.Fatal(weekly)
	}
	var events []admin.BindingEvent
	h, err := store.History(ctx, at.AddDate(0, 0, -7), at.AddDate(0, 0, -1), at.AddDate(0, 0, 1), func(e admin.BindingEvent) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []time.Time{at.AddDate(0, 0, -1), at} {
		if h.Users[d] != 1 || h.Usage[d].Rooms != 1 || h.Usage[d].Recognition != 1 {
			t.Fatalf("day %v users=%v usage=%v", d, h.Users, h.Usage)
		}
	}
	if h.Since == nil || h.Usage[at.AddDate(0, 0, -1)].AI != 3 || h.Usage[at].AI != 6 || h.Usage[at].VoIP != 4 || h.Usage[at].Call != 2 || len(events) < 7 || events[len(events)-1].Action != 1 || !events[len(events)-1].At.Equal(at) {
		t.Fatal(h, events)
	}
}

func TestOverviewProfileFallback(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { db.Close() })
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{"device_bind", "device_profile", "device_ota_state"} {
			db.Exec("DELETE FROM " + table + " WHERE device_id='ov175profile'")
		}
		db.Exec("DELETE FROM ota_firmware_releases WHERE id IN ('ov175target','ov175specific','ov175generic')")
		db.Exec("DELETE FROM board_resources WHERE id='ov175board'")
	})
	exec("INSERT INTO device_bind(device_id,user_id) VALUES('ov175profile',1)")
	exec("INSERT INTO board_resources(id,vendor,name,model,chip,summary,capabilities,adaptation_status,image_url,detail_slug) VALUES('ov175board','','','Board175X','资源芯片','',JSON_OBJECT(),'','','ov175board')")
	for _, r := range []struct{ id, rev, version, model string }{{"ov175target", "", "目标", "target175"}, {"ov175specific", "v1", "固件A", "Board175X"}, {"ov175generic", "", "通用", "Board175X"}} {
		exec(`INSERT INTO ota_firmware_releases(id,board_model,chip_model,firmware_family,hw_rev,version,build_number,download_url,file_size,sha256,signature,changelog,allowlist_device_ids,publish_status,published_at)
 VALUES(?,?,'资源芯片','系列A',?,?,7,'',0,'','','',JSON_ARRAY(),'published',NOW(6))`, r.id, r.model, r.rev, r.version)
	}
	exec("INSERT INTO device_profile(device_id,profile) VALUES('ov175profile',JSON_OBJECT())")
	exec("INSERT INTO device_ota_state(device_id,board_model,chip_model,hw_rev,firmware_family,current_version,current_build_number,target_release_id) VALUES('ov175profile','board175x','资源芯片','v1','系列A','固件A',7,'ov175target')")
	check := func(board, chip, version string, latest bool) {
		t.Helper()
		now := time.Now()
		v, err := NewOverview(db).Snapshot(context.Background(), now.Add(-time.Hour), now)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range checkHardwareGroups(t, db, v) {
			if d.ID != "ov175profile" {
				continue
			}
			if d.Board != board || d.Chip != chip || d.Firmware != version || d.Latest != latest {
				t.Fatalf("got %+v want %s %s %s latest=%v", d, board, chip, version, latest)
			}
			return
		}
		t.Fatal("missing device")
	}
	set := func(raw string) {
		t.Helper()
		exec("UPDATE device_profile SET profile=? WHERE device_id='ov175profile'", raw)
	}
	const nulls = `{"hardware":{"board_model":null,"chip_model":null,"hw_rev":null},"firmware_version":null,"firmware_family":null,"build_number":null}`
	const placeholders = `{"hardware":{"board_model":" NULL ","chip_model":"NuLl"},"firmware_version":"null","firmware_family":" nUlL "}`
	for _, raw := range []string{nulls, placeholders, `{}`, `{"hardware":{"board_model":42,"chip_model":{},"hw_rev":false},"firmware_version":[],"firmware_family":true,"build_number":"3"}`, `{"hardware":{"board_model":" ","chip_model":" ","hw_rev":" "},"firmware_version":" ","firmware_family":" ","build_number":2.5}`} {
		set(raw)
		check("Board175X", "资源芯片", "固件A", true)
	}
	exec("UPDATE device_ota_state SET hw_rev='v2',current_version='通用',chip_model='' WHERE device_id='ov175profile'")
	check("Board175X", "资源芯片", "通用", true)
	exec("UPDATE device_ota_state SET board_model='',current_build_number=1 WHERE device_id='ov175profile'")
	check("TARGET175", "", "通用", false)
	const valid = `{"hardware":{"board_model":" Board175X ","chip_model":" 资源芯片 ","hw_rev":" v1 "},"firmware_version":" 固件A ","firmware_family":" 系列A ","build_number":7}`
	set(valid)
	check("Board175X", "资源芯片", "固件A", true)
	set(strings.Replace(valid, "固件A", "固件a", 1))
	check("Board175X", "资源芯片", "固件a", false)
	set(strings.Replace(valid, "系列A", "系列a", 1))
	check("Board175X", "资源芯片", "固件A", false)
	set(placeholders)
	exec("UPDATE device_ota_state SET board_model='goodboard',chip_model='goodchip' WHERE device_id='ov175profile'")
	check("GOODBOARD", "goodchip", "通用", false)
	exec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES('ov175profile',1,1,NOW())")
	t.Cleanup(func() { db.Exec("DELETE FROM device_bind_log WHERE device_id='ov175profile'") })
	verifyHistory := func(want string) {
		now := time.Now()
		got := "missing"
		_, err := NewOverview(db).History(context.Background(), now.AddDate(0, 0, -7), now, now.AddDate(0, 0, 1), func(e admin.BindingEvent) {
			if e.Device == "ov175profile" {
				got = e.Board
			}
		})
		if err != nil || got != want {
			t.Fatal("history", got, err)
		}
	}
	verifyHistory("GOODBOARD")
	exec("DELETE FROM device_ota_state WHERE device_id='ov175profile'")
	check("", "", "", false)
	verifyHistory("")
	set(nulls)
	check("", "", "", false)
}

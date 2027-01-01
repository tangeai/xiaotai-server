package adminmysql

import (
	"context"
	"fmt"
	"testing"
	"time"

	"thing-connect/internal/admin"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestOverviewBoundaries(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { db.Close() })
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	bj := time.FixedZone("CST", 8*3600)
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
		db.Exec("DELETE FROM feature_usage_daily WHERE stat_date='2037-02-02' AND feature_key='ai_talk'")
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
		exec("INSERT INTO users(email,password,created_at) VALUES(?,'',?)", id+"@example.invalid", ts.Local())
		exec("INSERT INTO user_connection(user_id,registration_ip) SELECT id,'8.8.8.8' FROM users WHERE email=?", id+"@example.invalid")
		exec("INSERT INTO call_rooms(room_id,room_code,owner_user_id,status,participant_limit,created_at) VALUES(?,'123456',1,'closed',5,?)", id, ts.Local())
		exec("INSERT INTO recognition_task(device_id,request_id,bind_id,fingerprint,config_revision,month,units,charged,status,snapshot,created_at) VALUES(?,'a','','',1,'2037-02',1,TRUE,'done',JSON_OBJECT(),?),(?,'b','','',1,'2037-02',1,FALSE,'discarded',JSON_OBJECT(),?)", id, utcDate(ts), id, utcDate(ts))
	}
	for i := 0; i < 4; i++ {
		id := fmt.Sprintf("overview175-%d", i)
		exec("INSERT INTO device_bind(device_id,user_id,bind_time) VALUES(?,1,?)", id, at.Local())
		exec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES(?,1,1,?)", id, before.Local())
	}
	exec("INSERT INTO device_connection(device_id,last_online_ip,last_online_at) VALUES('overview175-0','8.8.8.8',?)", at.Local())
	exec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES('overview175-dirty',1,2,?),('overview175-0',1,2,?),('overview175-0',1,1,?)", at.Local(), at.Local(), at.Local())
	for i, status := range []string{"accepted", "failed", "expired", "unknown", "unsubscribed", "cancelled", "queued"} {
		exec("INSERT INTO push_delivery(event_id,user_id,device_id,device_name,bind_id,event_type,generation,template_id,grant_id,occurred_at,reference_id,started_at,status,next_at) VALUES(?,175,'overview175-0','','','','','','',NOW(),?,?,?,NOW())", 17500+i, fmt.Sprintf("overview175-%d", i), utcDate(at), status)
	}
	for _, status := range []string{"accepted", "rejected", "unconfirmed", "not_sent"} {
		exec("INSERT INTO sms_delivery_log(requested_at_ms,phone_mask,purpose,status,reason) VALUES(?,'','',?,'overview175')", at.UnixMilli(), status)
	}
	for i := 0; i < 2; i++ {
		if err := (mysql.FeatureUsage{DB: db}).AddDailyUsage(ctx, "ai_talk", map[int64]uint64{(at.Unix() + 28800) / 86400: 3}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := store.Snapshot(ctx, at, at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.PushOK != 1 || snapshot.PushTotal != 5 || snapshot.SMSOK != 1 || snapshot.SMSTotal != 3 || snapshot.New != 1 || snapshot.Binds != 1 || snapshot.Unbinds != 2 {
		t.Fatalf("snapshot %+v", snapshot)
	}
	got := map[string]string{}
	for _, d := range snapshot.Devices {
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
	if h.Since == nil || h.Usage[at].AI != 6 || len(events) < 7 || events[len(events)-1].Action != 1 || !events[len(events)-1].At.Equal(at) {
		t.Fatal(h, events)
	}
}

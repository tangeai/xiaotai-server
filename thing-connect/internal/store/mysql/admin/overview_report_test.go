package adminmysql

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/admin"
	admincache "thing-connect/internal/cache/admin"
	"thing-connect/internal/tz"
)

type reportPresence struct{}

func (reportPresence) OnlineCount(context.Context, []string) (int, bool) { return 0, false }

func weeklyReport(t *testing.T, db *sqlx.DB, start, end time.Time, refresh bool) admin.WeeklyOverview {
	t.Helper()
	service := admin.NewOverviewService(NewOverview(db), reportPresence{}, rollupLocator(false))
	v, err := service.Weekly(context.Background(), start.UTC(), end.UTC(), refresh)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOverviewReportTimezones(t *testing.T) {
	for _, zone := range []string{"+00:00", "+08:00"} {
		for _, loc := range []*time.Location{time.UTC, tz.Beijing} {
			t.Run(zone+"/"+loc.String(), func(t *testing.T) {
				start := time.Date(2008, 1, 6, 0, 0, 0, 0, tz.Beijing) // Sunday
				end := start.AddDate(0, 0, 366)
				db := rollupDB(t, zone, loc, start.Format(time.DateOnly), end.Format(time.DateOnly))
				defer db.Exec("DELETE FROM recognition_task WHERE device_id LIKE 'report179%'")
				defer db.Exec("DELETE FROM device_bind_log WHERE device_id='report179'")
				var off int
				if err := db.Get(&off, "SELECT TIMESTAMPDIFF(SECOND,UTC_TIMESTAMP(),NOW())"); err != nil {
					t.Fatal(err)
				}
				stamp := start.In(time.FixedZone("mysql", off)).Format(time.DateTime)
				db.MustExec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES('report179',1,1,?)", stamp)
				db.MustExec("INSERT INTO admin_stats_rollup_run(stat_date,run_mode) VALUES('2008-01-06','backfill'),('2008-01-07','daily_t1')")
				for _, delta := range []int{2, 4, 8, 46, 366} {
					db.MustExec("INSERT INTO admin_stats_daily_device_feature(stat_date,feature_key,device_id,usage_count) VALUES(?,'ai_talk','report179',9)", start.AddDate(0, 0, delta).Format(time.DateOnly))
				}
				db.MustExec("INSERT INTO admin_stats_daily_device_feature(stat_date,feature_key,device_id,usage_count) VALUES('2008-01-07','ai_recognition','report179',7)")
				for i, at := range []time.Time{start.Add(-time.Second), start, start.AddDate(0, 0, 1), end.Add(-time.Microsecond), end} {
					db.MustExec("INSERT INTO recognition_task(device_id,request_id,bind_id,fingerprint,config_revision,month,units,charged,status,snapshot,created_at) VALUES(?,?,'','',1,'2008-01',1,TRUE,'done',JSON_OBJECT(),?)", fmt.Sprintf("report179%d", i), fmt.Sprint(i), utcDate(at))
				}
				v := weeklyReport(t, db, start, end, false)
				if len(v.Features) != 7 || len(v.DeviceTotals) != 7 || len(v.Weeks) != 54 || v.Totals.Recognition != 3 || *v.DeviceTotals["ai_talk"] != 1 || *v.DeviceTotals["ai_recognition"] != 3 {
					t.Fatalf("%+v", v)
				}
				for i, f := range v.Features {
					if f.Unit != "台" || f.SubjectType != "device" || i > 0 && f.SortOrder <= v.Features[i-1].SortOrder {
						t.Fatal(f)
					}
					if f.Key == "ai_recognition" {
						if f.Since != nil || *v.Weeks[0].DeviceUsage[f.Key] != 1 {
							t.Fatal(f)
						}
						continue
					}
					if f.Since == nil || *f.Since != "2008-01-07" || v.Weeks[0].DeviceUsage[f.Key] != nil || v.Weeks[1].DeviceUsage[f.Key] == nil {
						t.Fatal(f)
					}
				}
				if *v.Weeks[1].DeviceUsage["ai_talk"] != 1 || *v.Weeks[2].DeviceUsage["ai_talk"] != 1 || *v.Weeks[7].DeviceUsage["ai_talk"] != 1 || *v.Weeks[1].DeviceUsage["device_watch"] != 0 || v.Weeks[0].Binds != 1 || v.Weeks[0].WeeklyUsers != nil {
					t.Fatal(v.Weeks[:3])
				}
				one := weeklyReport(t, db, start, start.AddDate(0, 0, 1), false)
				if one.DeviceTotals["device_call"] != nil {
					t.Fatal(one)
				}
				db.MustExec("DELETE FROM admin_stats_rollup_run WHERE stat_date='2008-01-07'")
				if got := weeklyReport(t, db, start, start.AddDate(0, 0, 3), false); *got.Features[0].Since != "2008-01-08" {
					t.Fatal(got.Features)
				}
			})
		}
	}
}

func TestOverviewArchivedAndLive(t *testing.T) {
	ctx := context.Background()
	today := tz.StartOfBeijingDay(time.Now())
	start, end := today.AddDate(0, 0, -1), today.AddDate(0, 0, 1)
	a, b := start.Format(time.DateOnly), today.Format(time.DateOnly)
	db := rollupDB(t, "+08:00", time.UTC, a, b)
	defer db.Exec("DELETE FROM recognition_task WHERE device_id LIKE 'report179%'")
	owner, _ := db.MustExec("INSERT INTO users(email,password) VALUES('owner179@example.com','unused')").LastInsertId()
	defer db.Exec("DELETE FROM users WHERE id=?", owner)
	guest, _ := db.MustExec("INSERT INTO users(email,password) VALUES('guest179@example.com','unused')").LastInsertId()
	defer db.Exec("DELETE FROM users WHERE id=?", guest)
	db.MustExec("INSERT INTO device_pool(device_id,device_key,status) VALUES('report179','unused',1)")
	defer db.Exec("DELETE FROM device_pool WHERE device_id='report179'")
	defer db.Exec("DELETE FROM device_bind WHERE device_id='report179'")
	defer db.Exec("DELETE FROM device_shares WHERE device_id='report179'")
	db.MustExec("INSERT INTO device_bind(device_id,user_id,bind_time) VALUES('report179',?,?)", owner, a)
	db.MustExec(`INSERT INTO device_shares(token_digest,binding_id,binding_revision,device_id,owner_id,expires_at,claimed_by) SELECT RANDOM_BYTES(32),id,binding_revision,device_id,user_id,UNIX_TIMESTAMP()+60,? FROM device_bind WHERE device_id='report179'`, guest)
	db.MustExec("INSERT INTO admin_stats_daily_overview(stat_date,new_users,eod_bound_devices,binds_count,wau_devices,wau_users,push_accepted,push_terminal_total,sms_accepted,sms_submitted_total,geo_ipdb_available) VALUES(?,30,1,3,7,8,4,5,6,9,1),(?,40,1,5,9,10,1,2,3,4,1)", a, b)
	db.MustExec("INSERT INTO admin_stats_daily_hardware(stat_date,dim_type,dim_value,device_count) VALUES(?,'board','yesterday',1),(?,'board','today',1)", a, b)
	db.MustExec("INSERT INTO admin_stats_daily_device_feature(stat_date,feature_key,device_id) VALUES(?,'ai_recognition','report179'),(?,'ai_recognition','report179-stale')", a, b)
	for i, id := range []string{"report179", "report179B", "report179b", "report179-free"} {
		db.MustExec("INSERT INTO recognition_task(device_id,request_id,bind_id,fingerprint,config_revision,month,units,charged,status,snapshot,created_at) VALUES(?,?,'','',1,'2026-01',1,?,'done',JSON_OBJECT(),?)", id, fmt.Sprint(i), i != 3, utcDate(today))
	}
	v := weeklyReport(t, db, start, end, false)
	last := v.Weeks[len(v.Weeks)-1]
	if last.Boards[0].Name != "today" || *last.WeeklyUsers != 10 || *last.WeeklyDevices != 9 || *v.DeviceTotals["ai_recognition"] != 2 {
		t.Fatal(v)
	}
	old := weeklyReport(t, db, start, today, true).Weeks[0]
	if old.New != 30 || old.Binds != 3 || old.Boards[0].Name != "yesterday" || *old.PushOK != 4 || old.SMSTotal != 9 {
		t.Fatal(old)
	}
	live := weeklyReport(t, db, start, end, true)
	if *live.DeviceTotals["ai_recognition"] != 3 || live.Weeks[0].Binds < 3 || live.Weeks[0].New < 30 {
		t.Fatal(live)
	}
	db.MustExec("DELETE FROM admin_stats_daily_overview WHERE stat_date=?", b)
	if got := weeklyReport(t, db, start, end, false); *got.DeviceTotals["ai_recognition"] != 3 || got.Weeks[len(got.Weeks)-1].WeeklyUsers != nil {
		t.Fatal(got)
	}
	store := NewOverview(db)
	snap, err := store.Snapshot(ctx, start, time.Now())
	if err != nil || snap.Pulse.ActiveShares < 1 {
		t.Fatal(snap, err)
	}
	db.MustExec("UPDATE device_bind SET binding_revision=binding_revision+1 WHERE device_id='report179'")
	next, err := store.Snapshot(ctx, start, time.Now())
	if err != nil || next.Pulse.ActiveShares != snap.Pulse.ActiveShares-1 {
		t.Fatal(next, err)
	}
}

func TestOverviewRollupParityAndGap(t *testing.T) {
	ctx := context.Background()
	a, b := "2013-05-08", "2013-05-09"
	db := rollupDB(t, "+08:00", time.UTC, a, b)
	defer db.Exec("DELETE FROM device_bind_log WHERE device_id='report179'")
	db.MustExec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES('report179',1,1,?)", a)
	start, _ := time.ParseInLocation(time.DateOnly, a, tz.Beijing)
	end := start.AddDate(0, 0, 2)
	before := weeklyReport(t, db, start, end, false).Weeks[0]
	r := admin.NewAnalyticsRollup(NewRollup(db), admincache.NewActivityReader(nil), rollupLocator(false))
	if err := r.Backfill(ctx, a, b, true); err != nil {
		t.Fatal(err)
	}
	after := weeklyReport(t, db, start, end, false).Weeks[0]
	if before.Binds != after.Binds || before.Bound != after.Bound || before.New != after.New || !reflect.DeepEqual(before.Boards, after.Boards) {
		t.Fatal(before, after)
	}
	db.MustExec("UPDATE admin_stats_daily_overview SET new_users=100 WHERE stat_date=?", b)
	db.MustExec("DELETE FROM admin_stats_daily_overview WHERE stat_date=?", a)
	if got := weeklyReport(t, db, start, end, false).Weeks[0]; got.New != before.New || got.Binds != before.Binds {
		t.Fatal(got)
	}
}

func TestOverviewGeoArchive(t *testing.T) {
	today := tz.StartOfBeijingDay(time.Now())
	start, end := today.AddDate(0, 0, -1), today.AddDate(0, 0, 1)
	a, b := start.Format(time.DateOnly), today.Format(time.DateOnly)
	db := rollupDB(t, "+08:00", time.UTC, a, b)
	geo := func(from, to time.Time, force bool) map[string]admin.GeoStats {
		t.Helper()
		service := admin.NewOverviewService(NewOverview(db), reportPresence{}, rollupLocator(false))
		g, err := service.Geo(context.Background(), from, to, force)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	var zero time.Time
	db.MustExec("INSERT INTO admin_stats_daily_overview(stat_date,geo_ipdb_available) VALUES(?,1),(?,1)", a, b)
	for _, date := range []string{a, b} {
		db.MustExec(`INSERT INTO admin_stats_daily_geo(stat_date,scope,subject_type,region_kind,country,province,city,item_count) VALUES
 (?,'new','user','domestic','','广东省','深圳市',2),(?,'new','user','hmt','','台湾省','',1),
 (?,'new','user','overseas','美国','','',3),(?,'new','device','unknown','','','',4)`, date, date, date, date)
	}
	if geo(zero, zero, false)["users"].Coverage.Available {
		t.Fatal("missing eod")
	}
	db.MustExec("INSERT INTO admin_stats_daily_geo(stat_date,scope,subject_type,region_kind,item_count) VALUES(?,'eod','user','unknown',9)", b)
	if g := geo(zero, zero, false); g["users"].Coverage.Unknown != 9 || !g["users"].Coverage.Available {
		t.Fatal(g)
	}
	g := geo(start, end, false)
	u := g["users"]
	if u.Total != 12 || u.Coverage.HMT != 2 || u.Coverage.Domestic != 4 || u.Overseas[0].Count != 6 || u.Cities[0].Province != "广东省" || u.Provinces[0].Count != 4 || g["devices"].Coverage.Unknown != 8 {
		t.Fatal(g)
	}
	if geo(zero, zero, true)["users"].Coverage.Available || geo(start, end, true)["users"].Coverage.Available || geo(start, today, true)["users"].Total != 6 {
		t.Fatal("refresh")
	}
	db.MustExec("UPDATE admin_stats_daily_overview SET geo_ipdb_available=0 WHERE stat_date=?", b)
	if geo(zero, zero, false)["users"].Coverage.Available || geo(start, end, false)["users"].Coverage.Available {
		t.Fatal("unavailable")
	}
	db.MustExec("DELETE FROM admin_stats_daily_overview WHERE stat_date=?", b)
	if geo(start, end, false)["users"].Coverage.Available {
		t.Fatal("missing day")
	}
}

package adminmysql

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"thing-connect/internal/admin"
	"thing-connect/internal/analytics"
	admincache "thing-connect/internal/cache/admin"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/tz"
)

type rollupLocator bool

func (l rollupLocator) Available() bool { return bool(l) }
func (rollupLocator) Locate(ip string) admin.GeoPlace {
	if ip == "" {
		return admin.GeoPlace{}
	}
	return admin.GeoPlace{Province: "北京市", City: "北京市"}
}

func rollupDB(t *testing.T, zone string, loc *time.Location, from, to string) *sqlx.DB {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml").Database
	dsn, err := driver.ParseDSN(cfg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	dsn.Loc = loc
	if dsn.Params == nil {
		dsn.Params = map[string]string{}
	}
	dsn.Params["time_zone"] = "'" + zone + "'"
	cfg.DSN = dsn.FormatDSN()
	db := testenv.OpenDatabaseOrSkip(t, cfg)
	t.Cleanup(func() { db.Close() })
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, table := range []string{"rollup_run", "daily_overview", "daily_hardware", "daily_geo", "daily_feature_usage", "daily_device_feature"} {
			db.Exec("DELETE FROM admin_stats_"+table+" WHERE stat_date BETWEEN ? AND ?", from, to)
		}
	})
	return db
}

func TestRollupLeaseFence(t *testing.T) {
	ctx := context.Background()
	const date = "2010-05-19"
	db := rollupDB(t, "+08:00", time.UTC, date, date)
	s := NewRollup(db)
	winners := make(chan admin.RollupLease, 2)
	for _, id := range []string{"a", "b"} {
		go func(id string) {
			l, ok, err := s.ClaimDay(ctx, date, id, "backfill", true)
			if ok && err != nil || !ok && !errors.Is(err, admin.ErrRollupBusy) {
				t.Error(err)
			}
			if !ok {
				l = admin.RollupLease{}
			}
			winners <- l
		}(id)
	}
	old, other := <-winners, <-winners
	if old.Worker == "" {
		old, other = other, old
	}
	if old.Worker == "" || other.Worker != "" {
		t.Fatal(old, other)
	}
	db.MustExec("UPDATE admin_stats_rollup_run SET lease_until=UTC_TIMESTAMP(6)+INTERVAL 1 SECOND WHERE stat_date=?", date)
	if err := s.RenewDay(ctx, old); err != nil {
		t.Fatal(err)
	}
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_rollup_run WHERE stat_date=? AND lease_until>UTC_TIMESTAMP()+INTERVAL 4 MINUTE", date)
	db.MustExec("UPDATE admin_stats_rollup_run SET lease_until=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE stat_date=?", date)
	if !errors.Is(s.RenewDay(ctx, old), admin.ErrRollupLease) {
		t.Fatal("revived lease")
	}
	next, ok, err := s.ClaimDay(ctx, date, "next", "daily_t1", false)
	if err != nil || !ok || next.Attempt != 2 {
		t.Fatal(next, err)
	}
	start, _ := time.ParseInLocation(time.DateOnly, date, tz.Beijing)
	day := admin.RollupDay{Start: start, Final: true}
	if err = s.CommitDay(ctx, old, day); !errors.Is(err, admin.ErrRollupLease) {
		t.Fatal(err)
	}
	checkCount(t, db, 0, "SELECT COUNT(*) FROM admin_stats_daily_overview WHERE stat_date=?", date)
	if !errors.Is(s.FailDay(ctx, old, "stale"), admin.ErrRollupLease) {
		t.Fatal("old worker failed successor")
	}
	if err = s.CommitDay(ctx, next, day); err != nil {
		t.Fatal(err)
	}
	if _, ok, err = s.ClaimDay(ctx, date, "test", "backfill", false); err != nil || ok {
		t.Fatal(ok, err)
	}
	l, ok, err := s.ClaimDay(ctx, date, "test", "backfill", true)
	if !ok || err != nil {
		t.Fatal(err)
	}
	if err = s.FailDay(ctx, l, strings.Repeat("错", 520)); err != nil {
		t.Fatal(err)
	}
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_rollup_run WHERE stat_date=? AND status='failed' AND CHAR_LENGTH(last_error)=512 AND lease_until IS NULL AND worker_id=''", date)
	defer db.Exec("DELETE FROM admin_stats_flush_batch WHERE service_name='rollup-test'")
	db.MustExec("INSERT INTO admin_stats_flush_batch VALUES(REPEAT('1',32),'rollup-test',UTC_TIMESTAMP()-INTERVAL 8 DAY),(REPEAT('2',32),'rollup-test',UTC_TIMESTAMP()-INTERVAL 6 DAY)")
	if err := s.CleanBatches(ctx); err != nil {
		t.Fatal(err)
	}
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_flush_batch WHERE service_name='rollup-test'")
}

func checkCount(t *testing.T, db *sqlx.DB, want int, q string, args ...any) {
	t.Helper()
	var n int
	if err := db.Get(&n, q, args...); err != nil || n != want {
		t.Fatalf("%s: got %d want %d, %v", q, n, want, err)
	}
}

func TestTodayBindingsAgainstReplay(t *testing.T) {
	for _, zone := range []string{"+00:00", "+08:00"} {
		for _, loc := range []*time.Location{time.UTC, tz.Beijing} {
			t.Run(zone+"/"+loc.String(), func(t *testing.T) {
				const date = "2011-08-15"
				db := rollupDB(t, zone, loc, date, date)
				// Keep fixtures on one session, independent of unrelated bindings
				// and historical logs left by other integration packages.
				db.SetMaxOpenConns(1)
				db.MustExec("CREATE TEMPORARY TABLE today_bind LIKE device_bind")
				db.MustExec("ALTER TABLE today_bind RENAME TO device_bind")
				db.MustExec("CREATE TEMPORARY TABLE today_log LIKE device_bind_log")
				db.MustExec("ALTER TABLE today_log RENAME TO device_bind_log")
				start, _ := time.ParseInLocation(time.DateOnly, date, tz.Beijing)
				end := start.AddDate(0, 0, 1)
				wall := time.UTC
				if zone == "+08:00" {
					wall = tz.Beijing
				}
				stamp := func(at time.Time) string { return at.In(wall).Format(time.DateTime) }
				ctx := context.Background()
				store := NewRollup(db)
				empty, err := store.TodayBindings(ctx, start)
				if err != nil || empty.Binds != 0 || empty.Unbinds != 0 || empty.BoundDevices != 0 || empty.Owners != 0 {
					t.Fatal(empty, err)
				}
				db.MustExec(`INSERT INTO device_bind_log(device_id,user_id,action,created_at)
 WITH RECURSIVE nums AS (SELECT 1 n UNION ALL SELECT n+1 FROM nums WHERE n<1000)
 SELECT 'old',1,2,'2010-01-01' FROM nums`)
				db.MustExec(`INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES
 ('a',1,1,?),('b',1,1,?),('a',1,2,?),('a',2,1,?),('c',2,1,?),('d',3,1,?),('d',3,2,?),('a',2,2,?)`,
					stamp(start.Add(-time.Second)), stamp(start), stamp(start), stamp(start),
					stamp(start.Add(time.Hour)), stamp(start.Add(time.Hour)), stamp(end.Add(-time.Second)), stamp(end))
				db.MustExec("INSERT INTO device_bind(device_id,user_id) VALUES ('a',2),('b',1),('c',2),('d',0)")
				got, err := store.TodayBindings(ctx, start.UTC())
				if err != nil {
					t.Fatal(err)
				}
				r := admin.NewAnalyticsRollup(store, admincache.NewActivityReader(nil), rollupLocator(false))
				if err := r.Backfill(ctx, date, date, true); err != nil {
					t.Fatal(err)
				}
				var replay [4]int
				if err := db.QueryRow("SELECT eod_bound_devices,bound_users,binds_count,unbinds_count FROM admin_stats_daily_overview WHERE stat_date=?", date).Scan(&replay[0], &replay[1], &replay[2], &replay[3]); err != nil {
					t.Fatal(err)
				}
				current := [4]int{got.BoundDevices, got.Owners, got.Binds, got.Unbinds}
				t.Logf("bound, owners, binds, unbinds: current=%v replay=%v", current, replay)
				if current != replay || replay != [4]int{3, 2, 4, 2} {
					t.Fatal("binding totals differ")
				}
				var plan string
				if err := db.Get(&plan, "EXPLAIN ANALYZE "+todayBindingActions, stamp(start), stamp(end)); err != nil {
					t.Fatal(err)
				}
				t.Log(plan)
				if !strings.Contains(plan, "idx_bind_log_created_action") || !strings.Contains(strings.ToLower(plan), "range scan") {
					t.Fatal("daily actions must use the time range index")
				}
			})
		}
	}
}

func TestRollupTimezones(t *testing.T) {
	for _, zone := range []string{"+00:00", "+08:00"} {
		for _, loc := range []*time.Location{time.UTC, tz.Beijing} {
			t.Run(zone+"/"+loc.String(), func(t *testing.T) {
				const first, last = "2012-01-01", "2012-01-09"
				db := rollupDB(t, zone, loc, first, last)
				ctx := context.Background()
				var offset int
				if err := db.Get(&offset, "SELECT TIMESTAMPDIFF(SECOND,UTC_TIMESTAMP(),NOW())"); err != nil {
					t.Fatal(err)
				}
				stamp := func(at time.Time) string { return at.In(time.FixedZone("mysql", offset)).Format(time.DateTime) }
				start, _ := time.ParseInLocation(time.DateOnly, first, tz.Beijing)
				end := start.AddDate(0, 0, 9)
				defer func() {
					for _, table := range []string{"device_bind_log", "recognition_task", "device_profile"} {
						db.Exec("DELETE FROM " + table + " WHERE device_id LIKE 'roll179-%'")
					}
					db.Exec("DELETE FROM users WHERE email LIKE 'roll179-%'")
					db.Exec("DELETE FROM feature_usage_daily WHERE stat_date=? AND feature_key='ai_talk'", first)
				}()
				db.MustExec("INSERT INTO device_profile(device_id,profile) VALUES('roll179-0',JSON_OBJECT('hardware',JSON_OBJECT('board_model','board179')))")
				for i := 0; i < 9; i++ {
					id := fmt.Sprintf("roll179-%d", i)
					at := start.AddDate(0, 0, i)
					db.MustExec("INSERT INTO users(email,password,created_at) VALUES(?,'',?)", id+"@example.invalid", stamp(at))
					db.MustExec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES(?,1,1,?),(?,1,2,?)", id, stamp(at), id, stamp(at.AddDate(0, 0, 2).Add(-time.Second)))
					db.MustExec("INSERT INTO recognition_task(device_id,request_id,bind_id,fingerprint,config_revision,month,units,charged,status,snapshot,created_at) VALUES(?,'a','','',1,'2012-01',1,TRUE,'done',JSON_OBJECT(),?)", id, utcDate(at))
				}
				db.MustExec("INSERT INTO feature_usage_daily(stat_date,feature_key,usage_count) VALUES(?,'ai_talk',99)", first)
				db.MustExec("INSERT INTO admin_stats_daily_device_feature(stat_date,feature_key,device_id,usage_count) VALUES(?,'device_call','callee',1),(?,'voip_call','v',10)", first, first)
				db.MustExec("INSERT INTO admin_stats_daily_feature_usage(stat_date,feature_key,usage_count) VALUES(?,'voip_call',7)", first)
				r := admin.NewAnalyticsRollup(NewRollup(db), admincache.NewActivityReader(nil), rollupLocator(false))
				run := func(to string, force bool) {
					t.Helper()
					if err := r.Backfill(ctx, first, to, force); err != nil {
						t.Fatal(err)
					}
				}
				run(first, false)
				run(last, false)
				checkCount(t, db, 9, "SELECT COUNT(*) FROM admin_stats_rollup_run WHERE stat_date BETWEEN ? AND ? AND status='finalized' AND attempts=1", first, last)
				var events []admin.BindingEvent
				h, err := NewOverview(db).History(ctx, start, start, end, func(e admin.BindingEvent) { events = append(events, e) })
				if err != nil {
					t.Fatal(err)
				}
				active := map[string]bool{}
				for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
					binds, unbinds := 0, 0
					for len(events) > 0 && events[0].At.Before(d.AddDate(0, 0, 1)) {
						e := events[0]
						events = events[1:]
						if e.Action == 1 {
							active[e.Device] = true
							if !e.At.Before(d) {
								binds++
							}
						} else {
							delete(active, e.Device)
							if !e.At.Before(d) {
								unbinds++
							}
						}
					}
					date := d.Format(time.DateOnly)
					checkCount(t, db, 1, `SELECT COUNT(*) FROM admin_stats_daily_overview WHERE stat_date=? AND new_users=? AND eod_bound_devices=? AND binds_count=? AND unbinds_count=? AND bound_users=1 AND dau_devices IS NULL AND push_accepted IS NULL AND active_shares_count IS NULL AND new_shares_claimed IS NULL AND geo_ipdb_available=0`, date, h.Users[d], len(active), binds, unbinds)
					checkCount(t, db, 2, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='ai_recognition' AND usage_count=? AND unique_subjects=1", date, h.Usage[d].Recognition)
				}
				checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_hardware WHERE stat_date=? AND source='backfill' AND dim_value='BOARD179'", first)
				checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='ai_talk' AND usage_count=99 AND unique_subjects IS NULL", first)
				checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='device_call' AND usage_count=0 AND unique_subjects=1", first)
				db.MustExec("UPDATE recognition_task SET charged=FALSE WHERE device_id='roll179-0'")
				run(first, true)
				checkCount(t, db, 0, "SELECT COUNT(*) FROM admin_stats_daily_device_feature WHERE stat_date=? AND feature_key='ai_recognition'", first)
				checkCount(t, db, 3, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=?", first)
				checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='voip_call' AND usage_count=7 AND unique_subjects=1", first)
			})
		}
	}
}

func TestRollupRecentAndGeoSkip(t *testing.T) {
	ctx := context.Background()
	day := tz.StartOfBeijingDay(time.Now()).AddDate(0, 0, -1)
	date := day.Format(time.DateOnly)
	db := rollupDB(t, "+08:00", time.UTC, date, date)
	defer func() {
		db.Exec("DELETE FROM device_profile WHERE device_id='roll179geo'")
		db.Exec("DELETE FROM device_bind WHERE device_id='roll179geo'")
		db.Exec("DELETE FROM user_connection WHERE user_id IN (SELECT id FROM users WHERE email='geo179@example.invalid')")
		db.Exec("DELETE FROM users WHERE email='geo179@example.invalid'")
	}()
	db.MustExec("INSERT INTO users(email,password,created_at) VALUES('geo179@example.invalid','',?)", date)
	db.MustExec("INSERT INTO user_connection(user_id,registration_ip) SELECT id,'8.8.8.8' FROM users WHERE email='geo179@example.invalid'")
	db.MustExec("INSERT INTO device_bind(device_id,user_id,bind_time) VALUES('roll179geo',1,?)", date)
	db.MustExec(`INSERT INTO device_profile(device_id,profile) VALUES('roll179geo',JSON_OBJECT('hardware',JSON_OBJECT('board_model','NULL','chip_model',NULL),'firmware_version','vCase179'))`)
	db.MustExec("INSERT INTO admin_stats_daily_feature_usage(stat_date,feature_key,usage_count) VALUES(?,'device_share_claim',17)", date)
	for _, available := range []bool{true, false} {
		if !available {
			db.MustExec("UPDATE admin_stats_daily_overview SET dau_users=19 WHERE stat_date=?", date)
		}
		r := admin.NewAnalyticsRollup(NewRollup(db), admincache.NewActivityReader(nil), rollupLocator(available))
		if err := r.Backfill(ctx, date, "", true); err != nil {
			t.Fatal(err)
		}
		checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_overview WHERE stat_date=? AND geo_ipdb_available=1 AND push_accepted IS NOT NULL AND new_shares_claimed=17 AND ota_latest_devices IS NOT NULL", date)
		checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_hardware WHERE stat_date=? AND source='rollup' AND dim_type='firmware' AND dim_value='vCase179'", date)
		checkCount(t, db, 2, "SELECT COUNT(*) FROM admin_stats_daily_geo WHERE stat_date=? AND subject_type='user' AND region_kind='domestic' AND city='北京市' AND country=''", date)
		checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_geo WHERE stat_date=? AND scope='new' AND subject_type='device' AND region_kind='unknown'", date)
	}
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_overview WHERE stat_date=? AND dau_users=19", date)
	db.MustExec("DELETE FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='device_share_claim'", date)
	r := admin.NewAnalyticsRollup(NewRollup(db), zeroActivity{}, rollupLocator(false))
	if err := r.Backfill(ctx, date, date, true); err != nil {
		t.Fatal(err)
	}
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_overview WHERE stat_date=? AND dau_users=0 AND new_shares_claimed=0 AND geo_ipdb_available=1", date)
}

type zeroActivity struct{}

func (zeroActivity) Activity(context.Context, time.Time, int) admin.ActivityCounts {
	var zero int64
	return admin.ActivityCounts{Users: &zero}
}

func TestRollupRecognitionChunks(t *testing.T) {
	const date = "2013-12-31"
	db := rollupDB(t, "+00:00", tz.Beijing, date, date)
	defer db.Exec("DELETE FROM recognition_task WHERE device_id LIKE 'chunk179-%'")
	const insert = `INSERT INTO recognition_task(device_id,request_id,bind_id,fingerprint,config_revision,month,units,charged,status,snapshot,created_at,pipeline) `
	db.MustExec(insert + `WITH RECURSIVE ids AS (SELECT 0 AS n UNION ALL SELECT n+1 FROM ids WHERE n<999)
 SELECT CONCAT('chunk179-',n),'one','','',1,'2013-12',1,TRUE,'done',JSON_OBJECT(),'2013-12-30 16:00:00','audio_direct' FROM (SELECT n FROM ids UNION ALL SELECT 1000) all_ids`)
	db.MustExec(insert + `VALUES ('chunk179-0','two','','',1,'2013-12',1,TRUE,'done',JSON_OBJECT(),'2013-12-31 15:59:59.999999','audio_asr_llm'),
 ('chunk179-1','three','','',1,'2013-12',1,FALSE,'done',JSON_OBJECT(),'2013-12-31 15:59:59','audio_asr_llm')`)
	r := admin.NewAnalyticsRollup(NewRollup(db), admincache.NewActivityReader(nil), rollupLocator(false))
	for i := 0; i < 2; i++ {
		if err := r.Backfill(context.Background(), date, date, true); err != nil {
			t.Fatal(err)
		}
		checkCount(t, db, 1001, "SELECT COUNT(*) FROM admin_stats_daily_device_feature WHERE stat_date=? AND feature_key='ai_recognition'", date)
		checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=? AND dim_key='' AND usage_count=1002 AND unique_subjects=1001", date)
		checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=? AND dim_key='pipeline' AND dim_val='audio_asr_llm' AND usage_count=1 AND unique_subjects=1", date)
	}
}

func TestRollupForcePreservesHistory(t *testing.T) {
	const date = "2014-06-05"
	db := rollupDB(t, "+08:00", time.UTC, date, date)
	ctx := context.Background()
	r := admin.NewAnalyticsRollup(NewRollup(db), admincache.NewActivityReader(nil), rollupLocator(false))
	run := func() {
		t.Helper()
		if err := r.Backfill(ctx, date, date, true); err != nil {
			t.Fatal(err)
		}
	}
	run()
	cols := strings.Fields("dau_users wau_users login_users_1d login_users_7d dau_devices wau_devices available_pool voip_authorized_devices active_shares_count new_shares_claimed push_accepted push_terminal_total ota_latest_devices ota_in_progress_devices ota_failed_devices")
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_overview WHERE stat_date=? AND geo_ipdb_available=0 AND "+strings.Join(cols, " IS NULL AND ")+" IS NULL", date)
	var values []string
	for i, col := range cols {
		values = append(values, fmt.Sprintf("%s=%d", col, i+1))
	}
	db.MustExec("UPDATE admin_stats_daily_overview SET geo_ipdb_available=1,"+strings.Join(values, ",")+" WHERE stat_date=?", date)
	db.MustExec("DELETE FROM admin_stats_daily_hardware WHERE stat_date=?", date)
	for _, dim := range []string{"chip", "board", "firmware", "ota_status"} {
		db.MustExec("INSERT INTO admin_stats_daily_hardware(stat_date,dim_type,dim_value,device_count,source) VALUES(?,?,'saved',23,'rollup')", date, dim)
	}
	db.MustExec("INSERT INTO admin_stats_daily_geo(stat_date,scope,subject_type,region_kind,item_count) VALUES(?,'eod','user','unknown',12)", date)
	defer func() {
		db.Exec("DELETE FROM users WHERE email='force179@example.invalid'")
		db.Exec("DELETE FROM device_bind_log WHERE device_id='force179'")
		db.Exec("DELETE FROM sms_delivery_log WHERE reason='force179'")
		db.Exec("DELETE FROM recognition_task WHERE device_id='force179'")
	}()
	db.MustExec("INSERT INTO users(email,password,created_at) VALUES('force179@example.invalid','',?)", date)
	db.MustExec("INSERT INTO device_bind_log(device_id,user_id,action,created_at) VALUES('force179',123,1,?)", date)
	day, _ := time.ParseInLocation(time.DateOnly, date, tz.Beijing)
	db.MustExec("INSERT INTO sms_delivery_log(requested_at_ms,phone_mask,purpose,status,reason) VALUES(?,'','','accepted','force179')", day.UnixMilli())
	db.MustExec("INSERT INTO recognition_task(device_id,request_id,bind_id,fingerprint,config_revision,month,units,charged,status,snapshot,created_at) VALUES('force179','a','','',1,'2014-06',1,TRUE,'done',JSON_OBJECT(),?)", utcDate(day))
	run()
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_overview WHERE stat_date=? AND new_users=1 AND binds_count=1 AND sms_accepted=1 AND geo_ipdb_available=1 AND "+strings.Join(values, " AND "), date)
	checkCount(t, db, 4, "SELECT COUNT(*) FROM admin_stats_daily_hardware WHERE stat_date=? AND source='rollup' AND device_count=23 AND dim_value='saved'", date)
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_geo WHERE stat_date=? AND item_count=12", date)
	checkCount(t, db, 1, "SELECT COUNT(*) FROM admin_stats_daily_device_feature WHERE stat_date=? AND feature_key='ai_recognition' AND device_id='force179' AND usage_count=1", date)
}

// Hide the finalized day from the preflight, as if catch-up committed
// between the range query and the row lock.
type stalePreflight struct{ *Rollup }

func (stalePreflight) Finalized(context.Context, string, string) (map[string]bool, error) {
	return map[string]bool{}, nil
}

func TestRollupCatchupWinsClaim(t *testing.T) {
	const first, last = "2015-02-01", "2015-02-02"
	db := rollupDB(t, "+00:00", time.UTC, first, last)
	s := stalePreflight{NewRollup(db)}
	r := admin.NewAnalyticsRollup(s, admincache.NewActivityReader(nil), rollupLocator(false))
	ctx := context.Background()
	db.MustExec("INSERT INTO admin_stats_rollup_run(stat_date,status,attempts) VALUES(?,'finalized',1)", first)
	if err := r.Backfill(ctx, first, last, false); err != nil {
		t.Fatal(err)
	}
	checkCount(t, db, 2, "SELECT COUNT(*) FROM admin_stats_rollup_run WHERE stat_date BETWEEN ? AND ? AND status='finalized' AND attempts=1", first, last)
	if _, ok, err := s.ClaimDay(ctx, first, "other", "backfill", true); !ok || err != nil {
		t.Fatal(err)
	}
	if err := r.Backfill(ctx, first, last, false); !errors.Is(err, admin.ErrRollupBusy) {
		t.Fatal(err)
	}
}

func TestRollupConcurrentCollector(t *testing.T) {
	const date = "2015-03-01"
	db := rollupDB(t, "+00:00", time.UTC, date, date)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := mysql.NewAnalytics(db)
	defer db.Exec("DELETE FROM admin_stats_flush_batch WHERE service_name='roll179-concurrent'")
	flush := func(i int) error {
		b := analytics.FlushBatch{BatchID: fmt.Sprintf("179a%028x", i), Service: "roll179-concurrent"}
		for _, feature := range []string{analytics.DeviceShareClaim, analytics.DeviceWatch} {
			b.Rows = append(b.Rows, analytics.Row{Key: analytics.Key{Date: date, Feature: feature}, Count: 2})
			b.DeviceRows = append(b.DeviceRows, analytics.DeviceRow{DeviceKey: analytics.DeviceKey{Date: date, Feature: feature, DeviceID: fmt.Sprintf("device%d", i%5)}, Count: 2})
		}
		return store.ApplyBatch(ctx, b)
	}
	if err := flush(0); err != nil {
		t.Fatal(err)
	}
	day, _ := time.ParseInLocation(time.DateOnly, date, tz.Beijing)
	aggregate := func() error {
		tx, err := db.BeginTxx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := rollupFeatures(ctx, tx, date, day); err != nil {
			return err
		}
		return tx.Commit()
	}
	done := make(chan error, 1)
	go func() {
		for i := 1; i <= 80; i++ {
			if err := flush(i); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for i := 0; i < 40; i++ {
		if err := aggregate(); err != nil {
			t.Error(err)
			break
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := aggregate(); err != nil {
		t.Fatal(err)
	}
	checkCount(t, db, 2, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key IN ('device_share_claim','device_watch') AND usage_count=162 AND unique_subjects=5", date)
	checkCount(t, db, 2, "SELECT COUNT(*) FROM admin_stats_daily_feature_usage WHERE stat_date=?", date)
}

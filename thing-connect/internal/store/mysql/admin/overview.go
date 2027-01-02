package adminmysql

import (
	"context"
	"database/sql"
	"time"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/admin"
	"thing-connect/internal/analytics"
	"thing-connect/internal/tz"
)

type Overview struct{ db *sqlx.DB }

func NewOverview(db *sqlx.DB) *Overview { return &Overview{db} }

const profileBoard = `CASE WHEN JSON_TYPE(p.profile->'$.hardware.board_model')='STRING' AND LOWER(TRIM(p.profile->>'$.hardware.board_model')) <> 'null' THEN NULLIF(TRIM(p.profile->>'$.hardware.board_model'),'') END`
const boardSource = ` LEFT JOIN device_profile p ON p.device_id=d.device_id
 LEFT JOIN device_ota_state o ON o.device_id=d.device_id
 LEFT JOIN ota_firmware_releases target ON target.id=o.target_release_id
 LEFT JOIN board_resources br ON br.model=COALESCE(` + profileBoard + `,NULLIF(TRIM(o.board_model),''),NULLIF(TRIM(target.board_model),'')) COLLATE utf8mb4_0900_ai_ci
 LEFT JOIN board_resources fallback ON fallback.id=target.board_id `
const boardName = `COALESCE(br.model,UPPER(` + profileBoard + `),UPPER(NULLIF(TRIM(o.board_model),'')),fallback.model,UPPER(NULLIF(TRIM(target.board_model),'')),'')`

const hardwareQuery = `WITH hardware AS (
 SELECT d.device_id,` + boardName + ` AS board,
 COALESCE(CASE WHEN JSON_TYPE(p.profile->'$.hardware.chip_model')='STRING' AND LOWER(TRIM(p.profile->>'$.hardware.chip_model')) <> 'null' THEN NULLIF(TRIM(p.profile->>'$.hardware.chip_model'),'') END,NULLIF(TRIM(o.chip_model),''),br.chip,fallback.chip,'') AS chip,
 COALESCE(CASE WHEN JSON_TYPE(p.profile->'$.firmware_version')='STRING' AND LOWER(TRIM(p.profile->>'$.firmware_version')) <> 'null' THEN NULLIF(TRIM(p.profile->>'$.firmware_version'),'') END,o.current_version,'') AS firmware,
 COALESCE(CASE WHEN JSON_TYPE(p.profile->'$.firmware_family')='STRING' AND LOWER(TRIM(p.profile->>'$.firmware_family')) <> 'null' THEN NULLIF(TRIM(p.profile->>'$.firmware_family'),'') END,o.firmware_family,'') AS family,
 COALESCE(CASE WHEN JSON_TYPE(p.profile->'$.build_number') IN ('INTEGER','UNSIGNED INTEGER')
 THEN CAST(p.profile->>'$.build_number' AS UNSIGNED) END,o.current_build_number) AS build,
 COALESCE(CASE WHEN JSON_TYPE(p.profile->'$.hardware.hw_rev')='STRING' THEN NULLIF(TRIM(p.profile->>'$.hardware.hw_rev'),'') END,NULLIF(TRIM(o.hw_rev),''),'') AS hw_rev,
 COALESCE(o.status,'') AS state FROM device_bind d ` + boardSource + ` WHERE d.user_id>0
 ), releases_by_date AS (
 SELECT board_model,chip_model,firmware_family,hw_rev,version,build_number,
 ROW_NUMBER() OVER(PARTITION BY board_model,chip_model,firmware_family,hw_rev ORDER BY published_at DESC,id DESC) AS position_no
 FROM ota_firmware_releases WHERE publish_status='published')
 SELECT h.device_id,h.board,h.chip,h.firmware,h.state,
 COALESCE(h.firmware COLLATE utf8mb4_bin=COALESCE(r.version,g.version) COLLATE utf8mb4_bin
 AND h.build=COALESCE(r.build_number,g.build_number),0) AS is_latest
 FROM hardware h
 LEFT JOIN releases_by_date r ON r.position_no=1 AND r.board_model=h.board COLLATE utf8mb4_0900_ai_ci
 AND r.chip_model=h.chip COLLATE utf8mb4_0900_ai_ci AND r.firmware_family=h.family COLLATE utf8mb4_bin
 AND r.hw_rev=h.hw_rev COLLATE utf8mb4_0900_ai_ci
 LEFT JOIN releases_by_date g ON g.position_no=1 AND g.board_model=h.board COLLATE utf8mb4_0900_ai_ci
 AND g.chip_model=h.chip COLLATE utf8mb4_0900_ai_ci AND g.firmware_family=h.family COLLATE utf8mb4_bin
 AND g.hw_rev='' AND r.version IS NULL`

// Group by exact bytes. Summary applies the same trimming, chip casing and
// missing-value rules as before, even on case/accent-insensitive databases.
const hardwareGroupsQuery = `SELECT CAST(board AS BINARY),CAST(chip AS BINARY),
 CAST(firmware AS BINARY),CAST(state AS BINARY),COUNT(*),SUM(is_latest)
 FROM (` + hardwareQuery + `) AS devices GROUP BY 1,2,3,4`

// MySQL defaults and Go time.Time parameters use independent wall clocks.
// Probe both on the connection that executes the report.
type reportClock struct {
	dbLoc                           *time.Location
	mysqlOffsetSec, driverOffsetSec int
}

func sessionClock(ctx context.Context, tx *sqlx.Tx) (reportClock, error) {
	probe := time.Now().UTC().Truncate(time.Second)
	var c reportClock
	err := tx.QueryRowContext(ctx, `SELECT TIMESTAMPDIFF(SECOND, UTC_TIMESTAMP(), NOW()), TIMESTAMPDIFF(SECOND, ?, ?)`, probe.Format(time.DateTime), probe).Scan(&c.mysqlOffsetSec, &c.driverOffsetSec)
	c.dbLoc = time.FixedZone("mysql", c.mysqlOffsetSec)
	return c, err
}

func (c reportClock) stamp(t time.Time) string { return t.In(c.dbLoc).Format(time.DateTime) }

func utcDate(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05.000000") }

func (s *Overview) Snapshot(ctx context.Context, week, now time.Time) (admin.OverviewSnapshot, error) {
	var v admin.OverviewSnapshot
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return v, err
	}
	defer tx.Rollback()
	since := now.Add(-7 * 24 * time.Hour)
	clock, err := sessionClock(ctx, tx)
	if err != nil {
		return v, err
	}
	day := clock.stamp(now.Add(-24 * time.Hour))
	from, to := clock.stamp(week), clock.stamp(now)
	p := &v.Pulse
	err = tx.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM users),
 (SELECT COUNT(DISTINCT user_id) FROM device_bind WHERE user_id>0),
 (SELECT COUNT(*) FROM users WHERE created_at>=? AND created_at<?),
 (SELECT COUNT(*) FROM device_connection c JOIN device_bind d ON d.device_id=c.device_id WHERE d.user_id>0 AND c.last_online_at>=? AND c.last_online_at<?),
 (SELECT COUNT(*) FROM user_connection c JOIN users u ON u.id=c.user_id WHERE c.last_login_at>=? AND c.last_login_at<?),
 (SELECT COUNT(*) FROM device_pool p LEFT JOIN device_bind b ON b.device_id=p.device_id WHERE p.status=0 AND b.id IS NULL),
 (SELECT COUNT(DISTINCT a.device_id) FROM voip_device_auth a JOIN device_bind d ON d.device_id=a.device_id WHERE d.user_id>0 AND a.auth_status='active'),
 (SELECT COUNT(*) FROM cleanup_outbox),
 (SELECT COUNT(*) FROM device_shares s JOIN device_bind d ON d.id=s.binding_id AND d.device_id=s.device_id AND d.user_id=s.owner_id AND d.binding_revision=s.binding_revision WHERE s.claimed_by IS NOT NULL),
 (SELECT COUNT(*) FROM admin_jobs WHERE status IN (3,4))`, from, to, since, now, since, now).Scan(&v.Users, &v.Owners, &v.New, &v.Active, &v.Logins, &p.AvailablePool, &p.Authorized, &p.Cleanup, &p.ActiveShares, &p.Failed)
	if err != nil {
		return v, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(IF(action=1 AND created_at>=?,1,NULL)),COUNT(IF(action=2 AND created_at>=?,1,NULL)),
 COUNT(IF(action=1 AND created_at>=?,1,NULL)),COUNT(IF(action=2 AND created_at>=?,1,NULL))
 FROM device_bind_log WHERE created_at>=LEAST(?,?) AND created_at<?`, from, from, day, day, from, day, to).Scan(&v.Binds, &v.Unbinds, &p.Binds24H, &p.Unbinds24H)
	if err != nil {
		return v, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(IF(status='accepted',1,NULL)),COUNT(*) FROM push_delivery WHERE started_at>=? AND started_at<? AND status IN ('accepted','failed','expired','unknown','unsubscribed')`, utcDate(since), utcDate(now)).Scan(&v.PushOK, &v.PushTotal)
	if err != nil {
		return v, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(IF(status='accepted',1,NULL)),COUNT(*) FROM sms_delivery_log WHERE requested_at_ms>=? AND requested_at_ms<? AND status IN ('accepted','rejected','unconfirmed')`, since.UnixMilli(), now.UnixMilli()).Scan(&v.SMSOK, &v.SMSTotal)
	if err != nil {
		return v, err
	}
	if err := tx.SelectContext(ctx, &v.DeviceIDs, "SELECT device_id FROM device_bind WHERE user_id>0"); err != nil {
		return v, err
	}
	rows, err := tx.QueryContext(ctx, hardwareGroupsQuery)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var d admin.OverviewHardwareGroup
		if err := rows.Scan(&d.Board, &d.Chip, &d.Firmware, &d.Status, &d.Count, &d.Latest); err != nil {
			return v, err
		}
		v.Groups = append(v.Groups, d)
	}
	return v, rows.Err()
}

func (s *Overview) Locations(ctx context.Context, start, end time.Time) ([]admin.IPCount, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	clock, err := sessionClock(ctx, tx)
	if err != nil {
		return nil, err
	}
	users := `SELECT COALESCE(NULLIF(TRIM(c.last_login_ip),''),TRIM(c.registration_ip),'') ip,COUNT(*) u,0 d FROM users u LEFT JOIN user_connection c ON c.user_id=u.id`
	devices := `SELECT COALESCE(TRIM(c.last_online_ip),'') ip,0 u,COUNT(*) d FROM device_bind b LEFT JOIN device_connection c ON c.device_id=b.device_id WHERE b.user_id>0`
	var args []any
	if !start.IsZero() {
		users += " WHERE u.created_at>=? AND u.created_at<?"
		devices += " AND b.bind_time>=? AND b.bind_time<?"
		args = []any{clock.stamp(start), clock.stamp(end), clock.stamp(start), clock.stamp(end)}
	}
	rows, err := tx.QueryContext(ctx, "SELECT ip,SUM(u),SUM(d) FROM ("+users+" GROUP BY ip UNION ALL "+devices+" GROUP BY ip) grouped_ips GROUP BY ip", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []admin.IPCount
	for rows.Next() {
		var c admin.IPCount
		if err := rows.Scan(&c.IP, &c.Users, &c.Devices); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Overview) History(ctx context.Context, previous, start, end time.Time, visit func(admin.BindingEvent)) (admin.OverviewHistory, error) {
	return s.Report(ctx, admin.ReportWindow{Previous: previous, Start: start, End: end}, visit)
}

func (s *Overview) Report(ctx context.Context, q admin.ReportWindow, visit func(admin.BindingEvent)) (admin.OverviewHistory, error) {
	previous, start, end := q.Previous, q.Start, q.End
	h := admin.OverviewHistory{Users: map[time.Time]int{}, Usage: map[time.Time]admin.UsageCounts{}}
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return h, err
	}
	defer tx.Rollback()
	clock, err := sessionClock(ctx, tx)
	if err != nil {
		return h, err
	}
	err = tx.QueryRowContext(ctx, `SELECT DATE_FORMAT(MIN(first_date),'%Y-%m-%d') FROM (
 SELECT MIN(stat_date) first_date FROM feature_usage_daily
 UNION ALL SELECT MIN(stat_date) FROM admin_stats_daily_feature_usage
 WHERE dim_key='' AND dim_val='' AND feature_key IN ('ai_talk','voip_call','device_call')) dates`).Scan(&h.Since)
	if err != nil {
		return h, err
	}
	scan := func(query string, read func(*sql.Rows) error, args ...any) error {
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if e := read(rows); e != nil {
				return e
			}
		}
		return rows.Err()
	}
	if !q.Today.IsZero() {
		if err := readDays(ctx, tx, q, &h); err != nil {
			return h, err
		}
		if err := reportDevices(ctx, tx, clock, q, &h); err != nil {
			return h, err
		}
		if err := prepareDays(ctx, tx, clock, q, &h); err != nil {
			return h, err
		}
	}
	if !h.SnapshotBindings {
		boards := map[string]string{}
		err = scan("SELECT d.device_id,"+boardName+" FROM (SELECT device_id FROM device_profile UNION SELECT device_id FROM device_ota_state) d"+boardSource, func(r *sql.Rows) error {
			var id, name string
			if err := r.Scan(&id, &name); err != nil {
				return err
			}
			boards[id] = name
			return nil
		})
		if err != nil {
			return h, err
		}
		err = scan("SELECT device_id,action,DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s') FROM device_bind_log WHERE created_at<? ORDER BY created_at,id", func(r *sql.Rows) error {
			var e admin.BindingEvent
			var stamp string
			if err := r.Scan(&e.Device, &e.Action, &stamp); err != nil {
				return err
			}
			at, err := time.ParseInLocation(time.DateTime, stamp, clock.dbLoc)
			if err != nil {
				return err
			}
			e.At = at
			e.Board = boards[e.Device]
			visit(e)
			return nil
		}, clock.stamp(end))
		if err != nil {
			return h, err
		}
	}
	bucket := func(add func(time.Time, int)) func(*sql.Rows) error {
		return func(r *sql.Rows) error {
			var d time.Time
			var n int
			if err := r.Scan(&d, &n); err != nil {
				return err
			}
			add(time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, tz.Beijing), n)
			return nil
		}
	}
	if !h.SnapshotBindings {
		h.Users = map[time.Time]int{}
		err = scan(`SELECT DATE(TIMESTAMPADD(SECOND, ?, created_at)),COUNT(*) FROM users WHERE created_at>=? AND created_at<? GROUP BY 1`,
			bucket(func(day time.Time, n int) { h.Users[day] = n }), tz.BeijingOffsetSeconds-clock.mysqlOffsetSec, clock.stamp(previous), clock.stamp(end))
		if err != nil {
			return h, err
		}
	}
	err = scan(`SELECT DATE(TIMESTAMPADD(SECOND, ?, created_at)),COUNT(*) FROM call_rooms WHERE created_at>=? AND created_at<? GROUP BY 1`,
		bucket(func(day time.Time, n int) { v := h.Usage[day]; v.Rooms = uint64(n); h.Usage[day] = v }), tz.BeijingOffsetSeconds-clock.driverOffsetSec, start, end)
	if err != nil {
		return h, err
	}
	err = scan(`SELECT stat_date,feature_key,usage_count FROM admin_stats_daily_feature_usage
 WHERE stat_date>=? AND stat_date<? AND dim_key='' AND dim_val='' AND feature_key IN ('ai_talk','voip_call','device_call')
 UNION ALL SELECT l.stat_date,l.feature_key,l.usage_count FROM feature_usage_daily l
 WHERE l.stat_date>=? AND l.stat_date<? AND NOT EXISTS (
 SELECT 1 FROM admin_stats_daily_feature_usage n WHERE n.stat_date=l.stat_date AND n.feature_key=l.feature_key AND n.dim_key='' AND n.dim_val='')
 UNION ALL SELECT DATE(created_at+INTERVAL 8 HOUR),'ai_recognition',COUNT(*) FROM recognition_task
 WHERE created_at>=? AND created_at<? AND charged=TRUE GROUP BY DATE(created_at+INTERVAL 8 HOUR)`, func(r *sql.Rows) error {
		var date time.Time
		var key string
		var n uint64
		if err := r.Scan(&date, &key, &n); err != nil {
			return err
		}
		day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, start.Location())
		v := h.Usage[day]
		switch key {
		case analytics.AITalk:
			v.AI += n
		case analytics.VoIPCall:
			v.VoIP += n
		case analytics.DeviceCall:
			v.Call += n
		case "ai_recognition":
			v.Recognition += n
		}
		h.Usage[day] = v
		return nil
	}, start.Format(time.DateOnly), end.Format(time.DateOnly), start.Format(time.DateOnly), end.Format(time.DateOnly), utcDate(start), utcDate(end))
	return h, err
}

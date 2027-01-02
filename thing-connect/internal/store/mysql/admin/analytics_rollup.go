package adminmysql

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	"thing-connect/internal/admin"
	"thing-connect/internal/tz"
)

type Rollup struct{ *Overview }

func NewRollup(db *sqlx.DB) *Rollup {
	if db == nil {
		panic("missing analytics database")
	}
	return &Rollup{NewOverview(db)}
}

func (s *Rollup) Finalized(ctx context.Context, from, to string) (map[string]bool, error) {
	var dates []string
	err := s.db.SelectContext(ctx, &dates, "SELECT DATE_FORMAT(stat_date,'%Y-%m-%d') FROM admin_stats_rollup_run WHERE status='finalized' AND stat_date BETWEEN ? AND ?", from, to)
	out := make(map[string]bool, len(dates))
	for _, date := range dates {
		out[date] = true
	}
	return out, err
}

const todayBindingActions = `SELECT COUNT(IF(action=1,1,NULL)),COUNT(IF(action=2,1,NULL))
 FROM device_bind_log WHERE created_at>=? AND created_at<?`

func (s *Rollup) TodayBindings(ctx context.Context, today time.Time) (admin.BindingDay, error) {
	var day admin.BindingDay
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return day, err
	}
	defer tx.Rollback()
	clock, err := sessionClock(ctx, tx)
	if err != nil {
		return day, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*),COUNT(DISTINCT user_id) FROM device_bind WHERE user_id>0").Scan(&day.BoundDevices, &day.Owners); err != nil {
		return day, err
	}
	// created_at defaults to MySQL's wall clock, independent of the driver location.
	start := tz.StartOfBeijingDay(today)
	err = tx.QueryRowContext(ctx, todayBindingActions, clock.stamp(start), clock.stamp(start.AddDate(0, 0, 1))).Scan(&day.Binds, &day.Unbinds)
	return day, err
}

func (s *Rollup) StreamBindings(ctx context.Context, end time.Time, visit func(admin.BindingEvent, int64)) error {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	clock, err := sessionClock(ctx, tx)
	if err != nil {
		return err
	}
	// Resolve current profiles once; avoid joining every historical event to
	// the mutable hardware tables. Match Overview.History's board fallback.
	boards := map[string]string{}
	profiles, err := tx.QueryContext(ctx, "SELECT d.device_id,"+boardName+" FROM (SELECT device_id FROM device_profile UNION SELECT device_id FROM device_ota_state) d"+boardSource)
	if err != nil {
		return err
	}
	defer profiles.Close()
	for profiles.Next() {
		var device, board string
		if err := profiles.Scan(&device, &board); err != nil {
			return err
		}
		boards[device] = board
	}
	if err := profiles.Err(); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT device_id,user_id,action,DATE_FORMAT(created_at,'%Y-%m-%d %H:%i:%s')
 FROM device_bind_log WHERE created_at<? ORDER BY created_at,id`, clock.stamp(end))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e admin.BindingEvent
		var user int64
		var stamp string
		if err := rows.Scan(&e.Device, &user, &e.Action, &stamp); err != nil {
			return err
		}
		e.At, err = time.ParseInLocation(time.DateTime, stamp, clock.dbLoc)
		if err != nil {
			return err
		}
		e.Board = boards[e.Device]
		visit(e, user)
	}
	return rows.Err()
}

func (s *Rollup) ClaimDay(ctx context.Context, date, worker, mode string, force bool) (admin.RollupLease, bool, error) {
	// Concurrent INSERT IGNORE on an existing row may deadlock on lock upgrade.
	for i := 0; ; i++ {
		l, ok, err := s.claim(ctx, date, worker, mode, force)
		var mysqlErr *driver.MySQLError
		if i >= 2 || !errors.As(err, &mysqlErr) || mysqlErr.Number != 1213 {
			return l, ok, err
		}
	}
}

func (s *Rollup) claim(ctx context.Context, date, worker, mode string, force bool) (admin.RollupLease, bool, error) {
	l := admin.RollupLease{Date: date, Worker: worker}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return l, false, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT IGNORE INTO admin_stats_rollup_run(stat_date) VALUES(?)", date); err != nil {
		return l, false, err
	}
	var status string
	var live bool
	err = tx.QueryRowContext(ctx, `SELECT status,COALESCE(lease_until>UTC_TIMESTAMP(6),0),attempts FROM admin_stats_rollup_run WHERE stat_date=? FOR UPDATE`, date).Scan(&status, &live, &l.Attempt)
	if err != nil || status == "finalized" && !force {
		return l, false, err
	}
	if status == "running" && live {
		return l, false, admin.ErrRollupBusy
	}
	_, err = tx.ExecContext(ctx, `UPDATE admin_stats_rollup_run SET status='running',worker_id=?,run_mode=?,attempts=attempts+1,
 lease_until=UTC_TIMESTAMP(6)+INTERVAL 5 MINUTE,started_at=UTC_TIMESTAMP(6),finished_at=NULL,duration_ms=0,last_error='' WHERE stat_date=?`, worker, mode, date)
	if err != nil {
		return l, false, err
	}
	l.Attempt++
	err = tx.Commit()
	return l, err == nil, err
}

const leaseGuard = ` WHERE stat_date=? AND worker_id=? AND attempts=? AND status='running' AND lease_until>UTC_TIMESTAMP(6)`

func fenced(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return admin.ErrRollupLease
	}
	return err
}

func (s *Rollup) RenewDay(ctx context.Context, l admin.RollupLease) error {
	return fenced(s.db.ExecContext(ctx, "UPDATE admin_stats_rollup_run SET lease_until=UTC_TIMESTAMP(6)+INTERVAL 5 MINUTE"+leaseGuard, l.Date, l.Worker, l.Attempt))
}

const finishDay = `UPDATE admin_stats_rollup_run SET status=?,worker_id='',lease_until=NULL,finished_at=UTC_TIMESTAMP(6),
 duration_ms=GREATEST(0,TIMESTAMPDIFF(MICROSECOND,started_at,UTC_TIMESTAMP(6)) DIV 1000),last_error=?`

func (s *Rollup) FailDay(ctx context.Context, l admin.RollupLease, summary string) error {
	msg := []rune(summary)
	return fenced(s.db.ExecContext(ctx, finishDay+leaseGuard, "failed", string(msg[:min(len(msg), 512)]), l.Date, l.Worker, l.Attempt))
}

func (s *Rollup) CleanBatches(ctx context.Context) error {
	for i := 0; i < 20; i++ {
		result, err := s.db.ExecContext(ctx, `DELETE FROM admin_stats_flush_batch WHERE flushed_at<UTC_TIMESTAMP(6)-INTERVAL 7 DAY ORDER BY flushed_at,batch_id LIMIT 5000`)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n < 5000 {
			return err
		}
	}
	return nil
}

func (s *Rollup) CommitDay(ctx context.Context, l admin.RollupLease, d admin.RollupDay) error {
	if l.Date != d.Start.Format(time.DateOnly) {
		return admin.ErrRollupLease
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	clock, err := sessionClock(ctx, tx)
	if err != nil {
		return err
	}
	hw, err := replaceDimensions(ctx, tx, l.Date, d)
	if err != nil {
		return err
	}
	if err = rollupFeatures(ctx, tx, l.Date, d.Start); err != nil {
		return err
	}
	if err = writeOverview(ctx, tx, clock, l.Date, d, hw); err != nil {
		return err
	}
	status := "refreshed"
	if d.Final {
		status = "finalized"
	}
	// Current read at the end, after every batch. A lost lease rolls back even
	// the first DELETE. Do not hold the run lock while the heartbeat is active.
	err = fenced(tx.ExecContext(ctx, finishDay+",rollup_version=1"+leaseGuard, status, "", l.Date, l.Worker, l.Attempt))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func replaceDimensions(ctx context.Context, tx *sqlx.Tx, date string, d admin.RollupDay) (admin.HardwareDay, error) {
	var hw admin.HardwareDay
	source := "backfill"
	if d.Recent {
		source = "rollup"
		rows, err := tx.QueryContext(ctx, hardwareQuery)
		if err != nil {
			return hw, err
		}
		defer rows.Close()
		for rows.Next() {
			var v admin.OverviewDevice
			if err = rows.Scan(&v.ID, &v.Board, &v.Chip, &v.Firmware, &v.Status, &v.Latest); err != nil {
				return hw, err
			}
			hw.Add(v)
		}
		if err = rows.Err(); err != nil {
			return hw, err
		}
	} else {
		var archived bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM admin_stats_daily_hardware WHERE stat_date=? AND source='rollup')", date).Scan(&archived); err != nil || archived {
			return hw, err
		}
		hw.Counts = make(map[[2]string]int, len(d.Boards))
		for board, n := range d.Boards {
			hw.Counts[[2]string{"board", board}] = n
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM admin_stats_daily_hardware WHERE stat_date=?", date); err != nil {
		return hw, err
	}
	var args []any
	keys := make([][2]string, 0, len(hw.Counts))
	for key := range hw.Counts {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b [2]string) int { return slices.Compare(a[:], b[:]) })
	for _, key := range keys {
		n := hw.Counts[key]
		args = append(args, date, key[0], key[1], n, source)
	}
	if err := insertChunks(ctx, tx, "INSERT INTO admin_stats_daily_hardware(stat_date,dim_type,dim_value,device_count,source) VALUES ", 5, args); err != nil {
		return hw, err
	}
	if d.Geo == nil {
		return hw, nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM admin_stats_daily_geo WHERE stat_date=?", date); err != nil {
		return hw, err
	}
	args = nil
	buckets := make([]admin.GeoBucket, 0, len(d.Geo))
	for k := range d.Geo {
		buckets = append(buckets, k)
	}
	geoKey := func(k admin.GeoBucket) []string {
		return []string{k.Scope, k.Subject, k.Kind, k.Country, k.Province, k.City}
	}
	slices.SortFunc(buckets, func(a, b admin.GeoBucket) int { return slices.Compare(geoKey(a), geoKey(b)) })
	for _, k := range buckets {
		n := d.Geo[k]
		args = append(args, date, k.Scope, k.Subject, k.Kind, k.Country, k.Province, k.City, n)
	}
	return hw, insertChunks(ctx, tx, "INSERT INTO admin_stats_daily_geo(stat_date,scope,subject_type,region_kind,country,province,city,item_count) VALUES ", 8, args)
}

func insertChunks(ctx context.Context, tx *sqlx.Tx, prefix string, width int, args []any) error {
	row := "(" + strings.TrimSuffix(strings.Repeat("?,", width), ",") + "),"
	for len(args) > 0 {
		n := min(len(args)/width, 1000)
		if _, err := tx.ExecContext(ctx, prefix+strings.TrimSuffix(strings.Repeat(row, n), ","), args[:n*width]...); err != nil {
			return err
		}
		args = args[n*width:]
	}
	return nil
}

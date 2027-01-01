package adminmysql

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/admin"
	"thing-connect/internal/tz"
)

func (s *Overview) GeoBuckets(ctx context.Context, scope string, from, to, today time.Time) (map[admin.GeoBucket]int, bool, error) {
	expected := int(to.Sub(from) / (24 * time.Hour))
	if expected <= 0 {
		return nil, false, nil
	}
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	a, b := from.Format(time.DateOnly), to.Format(time.DateOnly)
	var days int
	// A day with no new subjects legitimately has no "new" rows.
	err = tx.GetContext(ctx, &days, `SELECT COUNT(*) FROM admin_stats_daily_overview WHERE stat_date>=? AND stat_date<? AND geo_ipdb_available=1 AND (is_finalized=1 OR stat_date=?)`, a, b, today.Format(time.DateOnly))
	if err != nil || days != expected {
		return nil, false, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT subject_type,region_kind,country,province,city,SUM(item_count)
 FROM admin_stats_daily_geo WHERE scope=? AND stat_date>=? AND stat_date<? GROUP BY 1,2,3,4,5`, scope, a, b)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	buckets := map[admin.GeoBucket]int{}
	for rows.Next() {
		k := admin.GeoBucket{Scope: scope}
		var n int
		if err := rows.Scan(&k.Subject, &k.Kind, &k.Country, &k.Province, &k.City, &n); err != nil {
			return nil, false, err
		}
		buckets[k] = n
	}
	if scope == "eod" && len(buckets) == 0 {
		return nil, false, rows.Err()
	}
	return buckets, true, rows.Err()
}

func reportDate(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, tz.Beijing)
}

func readDays(ctx context.Context, tx *sqlx.Tx, q admin.ReportWindow, h *admin.OverviewHistory) error {
	h.Days = map[time.Time]*admin.ReportDay{}
	from, to := q.Previous.Format(time.DateOnly), q.End.Format(time.DateOnly)
	rows, err := tx.QueryContext(ctx, `SELECT stat_date,is_finalized,new_users,binds_count,unbinds_count,eod_bound_devices,wau_users,wau_devices,
 push_accepted,push_terminal_total,sms_accepted,sms_submitted_total FROM admin_stats_daily_overview WHERE stat_date>=? AND stat_date<?`, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var date time.Time
		var finalized bool
		var n int
		d := &admin.ReportDay{}
		if err := rows.Scan(&date, &finalized, &n, &d.Binds, &d.Unbinds, &d.BoundDevices, &d.WeeklyUsers, &d.WeeklyDevices, &d.PushOK, &d.PushTotal, &d.SMSOK, &d.SMSTotal); err != nil {
			return err
		}
		day := reportDate(date)
		// A nil entry marks a partial archive. Ignore its recognition details too.
		if day.Before(q.Today) && !finalized {
			h.Days[day] = nil
			continue
		}
		h.Days[day] = d
		h.Users[day] = n
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return nil
}

func prepareDays(ctx context.Context, tx *sqlx.Tx, c reportClock, q admin.ReportWindow, h *admin.OverviewHistory) error {
	h.SnapshotBindings = true
	for day := q.Start; day.Before(q.End); day = day.AddDate(0, 0, 1) {
		if !day.Equal(q.Today) && h.Days[day] == nil {
			h.SnapshotBindings = false
			break
		}
	}
	if !h.SnapshotBindings {
		// Preserve archived delivery counts even when replay is needed for bindings.
		missing := map[time.Time]*admin.ReportDay{}
		for day := q.Start; day.Before(q.End); day = day.AddDate(0, 0, 1) {
			if h.Days[day] == nil || day.Equal(q.Today) && q.Refresh {
				if h.Days[day] == nil {
					h.Days[day] = &admin.ReportDay{}
				}
				missing[day] = h.Days[day]
			}
		}
		return liveDeliveries(ctx, tx, q.Start, q.End, q.Today, missing)
	}
	liveToday := q.Refresh || h.Days[q.Today] == nil
	if liveToday && !q.Today.Before(q.Start) && q.Today.Before(q.End) {
		d := &admin.ReportDay{}
		if old := h.Days[q.Today]; old != nil {
			d.WeeklyUsers, d.WeeklyDevices = old.WeeklyUsers, old.WeeklyDevices
		}
		if err := todayOverview(ctx, tx, c, q.Today, d, h); err != nil {
			return err
		}
	}
	to := q.End.Format(time.DateOnly)
	// The comparison week may precede the first archived day.
	priorEnd := tz.StartOfBeijingWeek(q.Start)
	for day := q.Previous; day.Before(priorEnd); day = day.AddDate(0, 0, 1) {
		if h.Days[day] == nil {
			var count int
			if err := tx.GetContext(ctx, &count, "SELECT COUNT(*) FROM users WHERE created_at>=? AND created_at<?", c.stamp(day), c.stamp(day.AddDate(0, 0, 1))); err != nil {
				return err
			}
			h.Users[day] = count
		}
	}
	boards, err := tx.QueryContext(ctx, `SELECT stat_date,dim_value,device_count FROM admin_stats_daily_hardware
 WHERE dim_type='board' AND stat_date>=? AND stat_date<?`, q.Start.Format(time.DateOnly), to)
	if err != nil {
		return err
	}
	defer boards.Close()
	for boards.Next() {
		var stamp time.Time
		var name string
		var n int
		if err := boards.Scan(&stamp, &name, &n); err != nil {
			return err
		}
		day := reportDate(stamp)
		if day.Equal(q.Today) && liveToday {
			continue
		}
		d := h.Days[day]
		if d.Boards == nil {
			d.Boards = map[string]int{}
		}
		d.Boards[name] = n
	}
	if err := boards.Err(); err != nil {
		return err
	}
	for _, end := range q.Ends {
		d := h.Days[end.AddDate(0, 0, -1)]
		if d.BoundDevices > 0 && len(d.Boards) == 0 {
			h.SnapshotBindings = false
		}
	}
	return nil
}

func todayOverview(ctx context.Context, tx *sqlx.Tx, c reportClock, day time.Time, d *admin.ReportDay, h *admin.OverviewHistory) error {
	end := day.AddDate(0, 0, 1)
	a, b := c.stamp(day), c.stamp(end)
	var users int
	err := tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM users WHERE created_at>=? AND created_at<?),
 COUNT(IF(action=1,1,NULL)),COUNT(IF(action=2,1,NULL)) FROM device_bind_log WHERE created_at>=? AND created_at<?`, a, b, a, b).Scan(&users, &d.Binds, &d.Unbinds)
	if err != nil {
		return err
	}
	h.Users[day] = users
	h.Days[day] = d
	if err := liveDeliveries(ctx, tx, day, end, day, map[time.Time]*admin.ReportDay{day: d}); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+boardName+" AS board,COUNT(*) FROM device_bind d "+boardSource+" WHERE d.user_id>0 GROUP BY 1")
	if err != nil {
		return err
	}
	defer rows.Close()
	d.Boards = map[string]int{}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return err
		}
		name = strings.TrimSpace(name)
		if name == "" {
			name = "未上报"
		}
		d.Boards[name] += n
		d.BoundDevices += n
	}
	return rows.Err()
}

func liveDeliveries(ctx context.Context, tx *sqlx.Tx, start, end, today time.Time, days map[time.Time]*admin.ReportDay) error {
	pushStart := today.AddDate(0, 0, -6)
	if start.After(pushStart) {
		pushStart = start
	}
	for day, d := range days {
		d.PushOK, d.PushTotal = nil, nil
		if !day.Before(pushStart) {
			d.PushOK, d.PushTotal = new(int), new(int)
		}
		d.SMSOK, d.SMSTotal = 0, 0
	}
	rows, err := tx.QueryContext(ctx, `SELECT DATE(started_at+INTERVAL 8 HOUR),1,COUNT(IF(status='accepted',1,NULL)),COUNT(*) FROM push_delivery
 WHERE started_at>=? AND started_at<? AND status IN ('accepted','failed','expired','unknown','unsubscribed') GROUP BY 1
 UNION ALL SELECT DATE(TIMESTAMPADD(SECOND,requested_at_ms DIV 1000+28800,'1970-01-01 00:00:00')),0,COUNT(IF(status='accepted',1,NULL)),COUNT(*) FROM sms_delivery_log
 WHERE requested_at_ms>=? AND requested_at_ms<? AND status IN ('accepted','rejected','unconfirmed') GROUP BY 1`, utcDate(pushStart), utcDate(end), start.UnixMilli(), end.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var date time.Time
		var push bool
		var ok, total int
		if err := rows.Scan(&date, &push, &ok, &total); err != nil {
			return err
		}
		d := days[reportDate(date)]
		if d == nil {
			continue
		}
		if push {
			d.PushOK, d.PushTotal = &ok, &total
		} else {
			d.SMSOK, d.SMSTotal = ok, total
		}
	}
	return rows.Err()
}

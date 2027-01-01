package adminmysql

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/admin"
	"thing-connect/internal/analytics"
	"thing-connect/internal/tz"
)

func reportDevices(ctx context.Context, tx *sqlx.Tx, c reportClock, q admin.ReportWindow, h *admin.OverviewHistory) error {
	var keys []string
	for _, f := range analytics.Registry() {
		if f.Source == "collector" {
			keys = append(keys, f.Key)
		}
	}
	query, args, err := sqlx.In(`SELECT COALESCE(DATE_FORMAT(MIN(first_day),'%Y-%m-%d'),?) FROM (
 SELECT MIN(stat_date) first_day FROM admin_stats_daily_device_feature WHERE feature_key IN (?)
 UNION ALL SELECT MIN(stat_date) FROM admin_stats_rollup_run WHERE run_mode='today_refresh'
 UNION ALL SELECT DATE(TIMESTAMPADD(SECOND,?,applied_at)) FROM schema_migrations WHERE component='core' AND version=42) dates`,
		q.Today.Format(time.DateOnly), keys, tz.BeijingOffsetSeconds-c.mysqlOffsetSec)
	if err != nil {
		return err
	}
	if err := tx.GetContext(ctx, &h.CollectorSince, query, args...); err != nil {
		return err
	}
	var dates []time.Time
	if err := tx.SelectContext(ctx, &dates, `SELECT DISTINCT stat_date FROM admin_stats_daily_device_feature
 WHERE feature_key='ai_recognition' AND stat_date>=? AND stat_date<?`, q.Start.Format(time.DateOnly), q.End.Format(time.DateOnly)); err != nil {
		return err
	}
	// Complete snapshots include zero-recognition days. Detail-only historical
	// dates are usable unless an unfinished refresh explicitly marks them stale.
	archived := make(map[time.Time]bool, len(h.Days))
	for day, d := range h.Days {
		archived[day] = d != nil
	}
	for _, date := range dates {
		day := reportDate(date)
		if _, exists := h.Days[day]; !exists && day.Before(q.Today) {
			archived[day] = true
		}
	}
	if q.Refresh {
		delete(archived, q.Today)
	}

	source := "SELECT stat_date,feature_key,device_id FROM admin_stats_daily_device_feature WHERE stat_date>=? AND stat_date<?"
	params := []any{q.Start.Format(time.DateOnly), q.End.Format(time.DateOnly)}
	var stale, gaps []string
	for _, date := range dates {
		if !archived[reportDate(date)] {
			stale = append(stale, "?")
			params = append(params, date.Format(time.DateOnly))
		}
	}
	if len(stale) > 0 {
		source += " AND NOT(feature_key='ai_recognition' AND stat_date IN (" + strings.Join(stale, ",") + "))"
	}
	for day := q.Start; day.Before(q.End); {
		if archived[day] {
			day = day.AddDate(0, 0, 1)
			continue
		}
		from := day
		for day.Before(q.End) && !archived[day] {
			day = day.AddDate(0, 0, 1)
		}
		gaps = append(gaps, "(created_at>=? AND created_at<?)")
		params = append(params, utcDate(from), utcDate(day))
	}
	if len(gaps) > 0 {
		source += ` UNION ALL SELECT DATE(created_at+INTERVAL 8 HOUR),_ascii'ai_recognition' COLLATE ascii_bin,device_id COLLATE utf8mb4_bin
 FROM recognition_task WHERE charged=TRUE AND (` + strings.Join(gaps, " OR ") + ")"
	}
	// Anchor to Monday before clipping the first week. DATEDIFF keeps the
	// index monotonic across calendar years and ISO week 53.
	monday := tz.StartOfBeijingWeek(q.Start).Format(time.DateOnly)
	h.Devices = make(map[time.Time]map[string]int, len(q.Ends))
	h.TotalDevices = map[string]int{}
	rows, err := tx.QueryContext(ctx, "SELECT DATEDIFF(stat_date,?) DIV 7 AS week_idx,feature_key,COUNT(DISTINCT device_id) FROM ("+source+") devices GROUP BY week_idx,feature_key", append([]any{monday}, params...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var i, n int
		var key string
		if err := rows.Scan(&i, &key, &n); err != nil {
			return err
		}
		if i < 0 || i >= len(q.Ends) {
			return errors.New("weekly device bucket outside report window")
		}
		end := q.Ends[i]
		if h.Devices[end] == nil {
			h.Devices[end] = map[string]int{}
		}
		h.Devices[end][key] = n
	}
	if err := rows.Err(); err != nil {
		return err
	}
	totals, err := tx.QueryContext(ctx, "SELECT feature_key,COUNT(DISTINCT device_id) FROM ("+source+") devices GROUP BY feature_key", params...)
	if err != nil {
		return err
	}
	defer totals.Close()
	for totals.Next() {
		var key string
		var n int
		if err := totals.Scan(&key, &n); err != nil {
			return err
		}
		h.TotalDevices[key] = n
	}
	return totals.Err()
}

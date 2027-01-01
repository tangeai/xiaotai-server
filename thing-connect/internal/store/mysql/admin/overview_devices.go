package adminmysql

import (
	"context"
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
 UNION ALL SELECT MIN(stat_date) FROM admin_stats_rollup_run WHERE run_mode IN ('daily_t1','today_refresh')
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
	archived := make(map[time.Time]bool, len(dates))
	for _, date := range dates {
		archived[reportDate(date)] = true
	}
	liveToday := q.Refresh || h.Days[q.Today] == nil
	if liveToday {
		delete(archived, q.Today)
	}

	count := func(start, end time.Time) (map[string]int, error) {
		// Collapse consecutive missing days into indexed UTC ranges. A fully
		// archived interval needs only the detail table for exact device counts.
		var gaps []string
		args := []any{start.Format(time.DateOnly), end.Format(time.DateOnly)}
		source := "SELECT feature_key,device_id FROM admin_stats_daily_device_feature WHERE stat_date>=? AND stat_date<?"
		if liveToday && !q.Today.Before(start) && q.Today.Before(end) {
			source += " AND NOT(feature_key='ai_recognition' AND stat_date=?)"
			args = append(args, q.Today.Format(time.DateOnly))
		}
		for day := start; day.Before(end); {
			if archived[day] {
				day = day.AddDate(0, 0, 1)
				continue
			}
			from := day
			for day.Before(end) && !archived[day] {
				day = day.AddDate(0, 0, 1)
			}
			gaps = append(gaps, "(created_at>=? AND created_at<?)")
			args = append(args, utcDate(from), utcDate(day))
		}
		if len(gaps) > 0 {
			source += ` UNION ALL SELECT _ascii'ai_recognition' COLLATE ascii_bin,device_id COLLATE utf8mb4_bin
 FROM recognition_task WHERE charged=TRUE AND (` + strings.Join(gaps, " OR ") + ")"
		}
		// Deduplicate after combining IDs, including at the archive/live boundary.
		rows, err := tx.QueryContext(ctx, "SELECT feature_key,COUNT(DISTINCT device_id) FROM ("+source+") devices GROUP BY feature_key", args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		counts := map[string]int{}
		for rows.Next() {
			var key string
			var n int
			if err := rows.Scan(&key, &n); err != nil {
				return nil, err
			}
			counts[key] = n
		}
		return counts, rows.Err()
	}
	h.Devices = make(map[time.Time]map[string]int, len(q.Ends))
	start := q.Start
	for _, end := range q.Ends {
		counts, err := count(start, end)
		if err != nil {
			return err
		}
		h.Devices[end] = counts
		start = end
	}
	h.TotalDevices, err = count(q.Start, q.End)
	return err
}

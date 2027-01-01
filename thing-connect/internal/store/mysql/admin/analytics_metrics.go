package adminmysql

import (
	"context"
	"database/sql"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/admin"
	"thing-connect/internal/analytics"
)

func rollupFeatures(ctx context.Context, tx *sqlx.Tx, date string, start time.Time) error {
	// Group with the same binary identity as the detail PK. A device may use
	// multiple pipelines, so total UV must not sum their distinct counts.
	rows, err := tx.QueryContext(ctx, `SELECT device_id COLLATE utf8mb4_bin,pipeline COLLATE utf8mb4_bin,COUNT(*)
 FROM recognition_task WHERE created_at>=? AND created_at<? AND charged=TRUE GROUP BY 1,2`, utcDate(start), utcDate(start.AddDate(0, 0, 1)))
	if err != nil {
		return err
	}
	defer rows.Close()
	devices := map[string]int64{}
	type metric struct{ count, unique int64 }
	pipelines := map[string]metric{}
	var total int64
	for rows.Next() {
		var id, pipeline string
		var n int64
		if err := rows.Scan(&id, &pipeline, &n); err != nil {
			return err
		}
		devices[id] += n
		p := pipelines[pipeline]
		p.count += n
		p.unique++
		pipelines[pipeline] = p
		total += n
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM admin_stats_daily_device_feature WHERE stat_date=? AND feature_key='ai_recognition'", date); err != nil {
		return err
	}
	ids := make([]string, 0, len(devices))
	for id := range devices {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	args := make([]any, 0, len(ids)*4)
	for _, id := range ids {
		args = append(args, date, analytics.AIRecognition, id, devices[id])
	}
	if err := insertChunks(ctx, tx, "INSERT INTO admin_stats_daily_device_feature(stat_date,feature_key,device_id,usage_count) VALUES ", 4, args); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='ai_recognition'", date); err != nil {
		return err
	}
	args = nil
	if total > 0 {
		args = append(args, date, analytics.AIRecognition, "", "", total, len(ids))
	}
	for pipeline, p := range pipelines {
		args = append(args, date, analytics.AIRecognition, "pipeline", pipeline, p.count, p.unique)
	}
	if err := insertChunks(ctx, tx, "INSERT INTO admin_stats_daily_feature_usage(stat_date,feature_key,dim_key,dim_val,usage_count,unique_subjects) VALUES ", 6, args); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO admin_stats_daily_feature_usage(stat_date,feature_key,usage_count,unique_subjects)
 SELECT stat_date,feature_key,usage_count,NULL FROM feature_usage_daily WHERE stat_date=? AND feature_key IN ('ai_talk','voip_call','device_call')`, date); err != nil {
		return err
	}
	// Empty groups emit no row. A callee-only group is valid with zero calls.
	for _, f := range analytics.Registry() {
		if f.Source != "collector" {
			continue
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO admin_stats_daily_feature_usage(stat_date,feature_key,unique_subjects)
 SELECT stat_date,feature_key,COUNT(*) FROM admin_stats_daily_device_feature
 WHERE stat_date=? AND feature_key=? GROUP BY stat_date,feature_key
 ON DUPLICATE KEY UPDATE unique_subjects=VALUES(unique_subjects)`, date, f.Key)
		if err != nil {
			return err
		}
	}
	return nil
}

func writeOverview(ctx context.Context, tx *sqlx.Tx, clock reportClock, date string, d admin.RollupDay, hw admin.HardwareDay) error {
	start, end := d.Start, d.Start.AddDate(0, 0, 1)
	var users, newUsers, smsOK, smsTotal int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(IF(created_at>=?,1,NULL)) FROM users WHERE created_at<?`, clock.stamp(start), clock.stamp(end)).Scan(&users, &newUsers); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(IF(status='accepted',1,NULL)),COUNT(*) FROM sms_delivery_log WHERE requested_at_ms>=? AND requested_at_ms<? AND status IN ('accepted','rejected','unconfirmed')`, start.UnixMilli(), end.UnixMilli()).Scan(&smsOK, &smsTotal); err != nil {
		return err
	}
	var pushOK, pushTotal, pool, voip, shares, claimed sql.NullInt64
	if d.PushAvailable {
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(IF(status='accepted',1,NULL)),COUNT(*) FROM push_delivery WHERE started_at>=? AND started_at<? AND status IN ('accepted','failed','expired','unknown','unsubscribed')`, utcDate(start), utcDate(end)).Scan(&pushOK, &pushTotal); err != nil {
			return err
		}
	}
	if err := tx.QueryRowContext(ctx, `SELECT MAX(usage_count) FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='device_share_claim' AND dim_key='' AND dim_val=''`, date).Scan(&claimed); err != nil {
		return err
	}
	var latest, progress, failed *int
	if d.Recent {
		claimed.Valid = true
		latest, progress, failed = &hw.Latest, &hw.Progress, &hw.Failed
		err := tx.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM device_pool p LEFT JOIN device_bind b ON b.device_id=p.device_id WHERE p.status=0 AND b.id IS NULL),
 (SELECT COUNT(DISTINCT a.device_id) FROM voip_device_auth a JOIN device_bind d ON d.device_id=a.device_id WHERE d.user_id>0 AND a.auth_status='active'),
 (SELECT COUNT(*) FROM device_shares s JOIN device_bind d ON d.id=s.binding_id AND d.device_id=s.device_id AND d.user_id=s.owner_id AND d.binding_revision=s.binding_revision WHERE s.claimed_by IS NOT NULL)`).Scan(&pool, &voip, &shares)
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO admin_stats_daily_overview(
 stat_date,user_total,bound_users,new_users,dau_users,wau_users,login_users_1d,login_users_7d,
 eod_bound_devices,available_pool,binds_count,unbinds_count,dau_devices,wau_devices,voip_authorized_devices,
 active_shares_count,new_shares_claimed,push_accepted,push_terminal_total,sms_accepted,sms_submitted_total,
 ota_latest_devices,ota_in_progress_devices,ota_failed_devices,geo_ipdb_available,is_finalized,rollup_version,computed_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,UTC_TIMESTAMP(6))
 ON DUPLICATE KEY UPDATE
 user_total=VALUES(user_total),bound_users=VALUES(bound_users),new_users=VALUES(new_users),
 dau_users=VALUES(dau_users),wau_users=VALUES(wau_users),login_users_1d=VALUES(login_users_1d),login_users_7d=VALUES(login_users_7d),
 eod_bound_devices=VALUES(eod_bound_devices),available_pool=VALUES(available_pool),binds_count=VALUES(binds_count),unbinds_count=VALUES(unbinds_count),
 dau_devices=VALUES(dau_devices),wau_devices=VALUES(wau_devices),voip_authorized_devices=VALUES(voip_authorized_devices),
 active_shares_count=VALUES(active_shares_count),new_shares_claimed=VALUES(new_shares_claimed),
 push_accepted=VALUES(push_accepted),push_terminal_total=VALUES(push_terminal_total),sms_accepted=VALUES(sms_accepted),sms_submitted_total=VALUES(sms_submitted_total),
 ota_latest_devices=VALUES(ota_latest_devices),ota_in_progress_devices=VALUES(ota_in_progress_devices),ota_failed_devices=VALUES(ota_failed_devices),
 geo_ipdb_available=VALUES(geo_ipdb_available),is_finalized=VALUES(is_finalized),rollup_version=1,computed_at=VALUES(computed_at)`,
		date, users, d.Owners, newUsers, d.Users, d.WeeklyUsers, d.Logins, d.WeeklyLogins, d.BoundDevices, pool, d.Binds, d.Unbinds, d.Devices, d.WeeklyDevices, voip, shares, claimed, pushOK, pushTotal, smsOK, smsTotal, latest, progress, failed, d.Geo != nil, d.Final)
	return err
}

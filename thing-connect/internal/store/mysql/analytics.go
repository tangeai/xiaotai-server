package mysql

import (
	"context"
	"strings"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/analytics"
)

type analyticsStore struct{ db *sqlx.DB }

func NewAnalytics(db *sqlx.DB) analytics.CounterStore {
	if db == nil {
		panic("analytics requires MySQL")
	}
	return analyticsStore{db}
}

func (s analyticsStore) ApplyBatch(ctx context.Context, b analytics.FlushBatch) error {
	if len(b.Rows) == 0 && len(b.DeviceRows) == 0 {
		return nil
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "INSERT IGNORE INTO admin_stats_flush_batch(batch_id,service_name,flushed_at) VALUES (?,?,UTC_TIMESTAMP(6))", b.BatchID, b.Service)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return tx.Commit()
	}
	// Lock devices before the shared totals. Every chunk belongs to this
	// transaction, including the ledger insert.
	const chunkSize = 1000
	const increment = " ON DUPLICATE KEY UPDATE usage_count=usage_count+VALUES(usage_count)"
	for rows := b.DeviceRows; len(rows) > 0; {
		n := min(chunkSize, len(rows))
		args := make([]any, 0, n*4)
		for _, r := range rows[:n] {
			args = append(args, r.Date, r.Feature, r.DeviceID, r.Count)
		}
		q := "INSERT INTO admin_stats_daily_device_feature(stat_date,feature_key,device_id,usage_count) VALUES " + strings.TrimSuffix(strings.Repeat("(?,?,?,?),", n), ",") + increment
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
		rows = rows[n:]
	}
	for rows := b.Rows; len(rows) > 0; {
		n := min(chunkSize, len(rows))
		args := make([]any, 0, n*5)
		for _, r := range rows[:n] {
			args = append(args, r.Date, r.Feature, r.DimKey, r.DimVal, r.Count)
		}
		q := "INSERT INTO admin_stats_daily_feature_usage(stat_date,feature_key,dim_key,dim_val,usage_count) VALUES " + strings.TrimSuffix(strings.Repeat("(?,?,?,?,?),", n), ",") + increment
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
		rows = rows[n:]
	}
	return tx.Commit()
}

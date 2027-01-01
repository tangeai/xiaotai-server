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
	if len(b.Rows) == 0 {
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
	args := make([]any, 0, 5*len(b.Rows))
	for _, r := range b.Rows {
		args = append(args, r.Date, r.Feature, r.DimKey, r.DimVal, r.Count)
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO admin_stats_daily_feature_usage(stat_date,feature_key,dim_key,dim_val,usage_count) VALUES "+strings.TrimSuffix(strings.Repeat("(?,?,?,?,?),", len(b.Rows)), ",")+" ON DUPLICATE KEY UPDATE usage_count=usage_count+VALUES(usage_count)", args...)
	if err != nil {
		return err
	}
	return tx.Commit()
}

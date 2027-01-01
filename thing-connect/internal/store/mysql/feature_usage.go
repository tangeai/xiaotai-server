package mysql

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

type FeatureUsage struct{ DB *sqlx.DB }

func (s FeatureUsage) AddDailyUsage(ctx context.Context, key string, batch map[int64]uint64) error {
	if len(batch) == 0 {
		return nil
	}
	days := make([]int64, 0, len(batch))
	for day := range batch {
		days = append(days, day)
	}
	sort.Slice(days, func(i, j int) bool { return days[i] < days[j] })
	args := make([]any, 0, len(days)*3)
	for _, day := range days {
		args = append(args, time.Unix(day*86400, 0).UTC().Format(time.DateOnly), key, batch[day])
	}
	_, err := s.DB.ExecContext(ctx, "INSERT INTO feature_usage_daily(stat_date,feature_key,usage_count) VALUES "+strings.TrimSuffix(strings.Repeat("(?,?,?),", len(days)), ",")+" ON DUPLICATE KEY UPDATE usage_count=usage_count+VALUES(usage_count)", args...)
	return err
}

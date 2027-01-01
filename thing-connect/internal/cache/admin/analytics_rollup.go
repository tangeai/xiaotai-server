package admincache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/admin"
)

// ActivityReader supports backfill without Redis. Missing activity stays unknown.
type ActivityReader struct{ client *redis.Client }

func NewActivityReader(client *redis.Client) *ActivityReader { return &ActivityReader{client} }

// Activity reads all eligible windows in one round trip. Discard the entire
// sample on any command failure so a partial response cannot mix generations.
func (s *ActivityReader) Activity(parent context.Context, day time.Time, age int) admin.ActivityCounts {
	var out admin.ActivityCounts
	if s.client == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	pipe := s.client.Pipeline()
	type sample struct {
		exists, count *redis.IntCmd
		dest          **int64
	}
	var pending []sample
	queue := func(keys []string, dest **int64) {
		var exists *redis.IntCmd
		if age > 1 {
			exists = pipe.Exists(ctx, keys...)
		}
		pending = append(pending, sample{exists, pipe.PFCount(ctx, keys...), dest})
	}
	window := func(metric string, daily, weekly **int64) {
		keys := make([]string, 7)
		for i := range keys {
			keys[i] = "thingconnect:admin:stats:hll:" + metric + ":" + day.AddDate(0, 0, i-6).Format(time.DateOnly)
		}
		queue(keys[6:], daily)
		// The oldest day must still fit within the 35-day HLL retention.
		if age <= 28 {
			queue(keys, weekly)
		}
	}
	window("dau:user", &out.Users, &out.WeeklyUsers)
	window("login:user", &out.Logins, &out.WeeklyLogins)
	window("dau:device", &out.Devices, &out.WeeklyDevices)
	if _, err := pipe.Exec(ctx); err != nil {
		return out
	}
	for _, v := range pending {
		if v.exists == nil || v.exists.Val() > 0 {
			n := v.count.Val()
			*v.dest = &n
		}
	}
	return out
}

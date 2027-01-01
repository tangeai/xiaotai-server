package admincache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/admin"
)

// Activity uses PFCOUNT's native union. No temporary keys or TTL changes.
func (s *ActivityReader) Activity(parent context.Context, day time.Time, recent bool) admin.ActivityCounts {
	ctx, cancel := context.WithTimeout(parent, overviewTimeout)
	defer cancel()
	var out admin.ActivityCounts
	if s.client == nil {
		return out
	}
	count := func(keys []string) *int64 {
		if !recent {
			n, err := s.client.Exists(ctx, keys...).Result()
			if err != nil || n == 0 {
				return nil
			}
		}
		n, err := s.client.PFCount(ctx, keys...).Result()
		if err != nil {
			return nil
		}
		return &n
	}
	window := func(metric string) (*int64, *int64) {
		keys := make([]string, 7)
		for i := range keys {
			keys[i] = "thingconnect:admin:stats:hll:" + metric + ":" + day.AddDate(0, 0, i-6).Format(time.DateOnly)
		}
		return count(keys[6:]), count(keys)
	}
	out.Users, out.WeeklyUsers = window("dau:user")
	out.Logins, out.WeeklyLogins = window("login:user")
	out.Devices, out.WeeklyDevices = window("dau:device")
	return out
}

// ActivityReader supports backfill without Redis. Missing activity stays unknown.
type ActivityReader struct{ client *redis.Client }

func NewActivityReader(client *redis.Client) *ActivityReader { return &ActivityReader{client} }

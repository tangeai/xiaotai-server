package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/analytics"
)

type analyticsHLL struct{ client *redis.Client }

func NewAnalyticsHLL(client *redis.Client) analytics.HLLStore {
	if client == nil {
		panic("analytics requires Redis")
	}
	return analyticsHLL{client}
}

func (s analyticsHLL) AddMembers(ctx context.Context, batch map[string][]string) error {
	_, err := s.client.Pipelined(ctx, func(p redis.Pipeliner) error {
		for suffix, ids := range batch {
			key := "thingconnect:admin:stats:hll:" + suffix
			for start := 0; start < len(ids); start += 256 {
				chunk := ids[start:min(start+256, len(ids))]
				members := make([]any, len(chunk))
				for i, id := range chunk {
					members[i] = id
				}
				p.PFAdd(ctx, key, members...)
			}
			p.Expire(ctx, key, 35*24*time.Hour)
		}
		return nil
	})
	return err
}

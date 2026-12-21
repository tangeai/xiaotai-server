// Package admincache reads Redis projections for Admin Server.
package admincache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/admin"
	"thing-connect/internal/presence/redisview"
)

type AdminPresenceReader struct{ view redisview.DeviceList }

func NewAdminPresenceReader(client *redis.Client) *AdminPresenceReader {
	return &AdminPresenceReader{view: redisview.DeviceList{Client: client}}
}

func (r *AdminPresenceReader) Read(ctx context.Context, ids []string) (map[string]admin.DevicePresence, error) {
	snapshot, err := r.view.ReadSnapshot(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make(map[string]admin.DevicePresence, len(ids))
	for _, id := range ids {
		raw, online := snapshot.Projections[id]
		if !online && !snapshot.CoversMissing {
			continue
		}
		value := admin.DevicePresence{Online: online}
		if seen, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			value.LastSeenAt = &seen
		}
		result[id] = value
	}
	return result, nil
}

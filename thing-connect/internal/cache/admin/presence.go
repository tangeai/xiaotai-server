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

func (r *AdminPresenceReader) OnlineCount(ctx context.Context, ids []string) (int, bool) {
	covered, err := r.view.CoversMissing(ctx)
	if err != nil || !covered {
		return 0, false
	}
	count := 0
	const keysPerCommand, commandsPerBatch = 1000, 10
	for len(ids) > 0 {
		pipe := r.view.Client.Pipeline()
		commands := make([]*redis.SliceCmd, 0, commandsPerBatch)
		for len(ids) > 0 && len(commands) < commandsPerBatch {
			n := min(keysPerCommand, len(ids))
			keys := make([]string, n)
			for i, id := range ids[:n] {
				keys[i] = "online:sn_" + id
			}
			commands = append(commands, pipe.MGet(ctx, keys...))
			ids = ids[n:]
		}
		if _, err := pipe.Exec(ctx); err != nil {
			return 0, false
		}
		for _, cmd := range commands {
			for _, v := range cmd.Val() {
				if raw, ok := v.(string); ok && raw != "" {
					count++
				}
			}
		}
	}
	return count, true
}

// Package redisview reads the Device-owned presence projection for device queries.
package redisview

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/presence"
	"thing-connect/internal/servicestatus"
)

type DeviceList struct{ Client *redis.Client }

// Snapshot contains nonempty online records and the coverage needed to
// interpret an absent or empty record as offline.
type Snapshot struct {
	Projections   map[string]string
	CoversMissing bool
}

// ReadSnapshot reads online records and consumer heartbeats in one MGET
// after looking up the registered Device instances.
func (r DeviceList) ReadSnapshot(ctx context.Context, ids []string) (Snapshot, error) {
	if len(ids) == 0 {
		return Snapshot{}, nil
	}
	heartbeats, err := servicestatus.DeviceHeartbeatKeys(ctx, r.Client)
	if err != nil {
		return Snapshot{}, err
	}
	keys := make([]string, 0, len(ids)+len(heartbeats))
	for _, id := range ids {
		keys = append(keys, "online:sn_"+id)
	}
	values, err := r.Client.MGet(ctx, append(keys, heartbeats...)...).Result()
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Projections: make(map[string]string, len(ids))}
	for i, id := range ids {
		if value, ok := values[i].(string); ok && value != "" {
			snapshot.Projections[id] = value
		}
	}
	snapshot.CoversMissing = coversMissingDevices(values[len(ids):], time.Now())
	return snapshot, nil
}

// CoversMissing checks fleet coverage without reading per-device projections.
func (r DeviceList) CoversMissing(ctx context.Context) (bool, error) {
	keys, err := servicestatus.DeviceHeartbeatKeys(ctx, r.Client)
	if err != nil || len(keys) == 0 {
		return false, err
	}
	values, err := r.Client.MGet(ctx, keys...).Result()
	if err != nil {
		return false, err
	}
	return coversMissingDevices(values, time.Now()), nil
}

// DeviceOnline requires a known status for every device in a User result.
func (r DeviceList) DeviceOnline(ctx context.Context, ids []string) (map[string]bool, error) {
	snapshot, err := r.ReadSnapshot(ctx, ids)
	if err != nil {
		return nil, err
	}
	online := make(map[string]bool, len(ids))
	for _, id := range ids {
		_, hasProjection := snapshot.Projections[id]
		if !hasProjection && !snapshot.CoversMissing {
			return nil, errors.New("device presence coverage unavailable")
		}
		online[id] = hasProjection
	}
	return online, nil
}

func coversMissingDevices(samples []any, now time.Time) bool {
	covered := false
	for _, sample := range samples {
		if sample == nil { // An expired index member is not a running instance.
			continue
		}
		raw, ok := sample.(string)
		var inst servicestatus.Instance
		if !ok || json.Unmarshal([]byte(raw), &inst) != nil || inst.Service != "device-server" || !inst.CurrentAt(now) {
			return false
		}
		// Only live projection inputs govern missing records. The independent
		// presence_connections dependency reports MySQL IP propagation.
		if inst.Dependencies["mqtt"] != "healthy" || inst.Dependencies["presence"] != "healthy" || inst.Dependencies["redis"] != "healthy" {
			return false
		}
		if inst.StartedAt.IsZero() || inst.StartedAt.After(inst.LastHeartbeat) {
			return false
		}
		// One established consumer can cover a rolling restart. A freshly
		// started fleet needs a complete broker listing or one heartbeat TTL.
		reconciled := time.UnixMilli(inst.Metrics["presence_reconcile_last_ms"])
		listedSinceStart := !reconciled.Before(inst.StartedAt.Truncate(time.Millisecond)) && !reconciled.After(inst.LastHeartbeat)
		if listedSinceStart || inst.LastHeartbeat.Sub(inst.StartedAt) >= presence.TTL {
			covered = true
		}
	}
	return covered
}

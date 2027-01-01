package admin

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"thing-connect/internal/tz"
)

var ErrOverviewTemporarilyUnavailable = errors.New("overview temporarily unavailable")

// OverviewCache returns nil for a miss and the remaining TTL for a hit.
// SetNegative must never replace an existing positive entry.
type OverviewCache interface {
	Get(context.Context, string) (*OverviewEnvelope, time.Duration, error)
	Set(context.Context, string, json.RawMessage, time.Duration) error
	SetNegative(context.Context, string, time.Duration) error
	AllowRefresh(context.Context, string, time.Duration) (bool, error)
	AllowAdminRefreshBurst(context.Context, int64, time.Duration, int) (bool, error)
}
type OverviewEnvelope struct {
	OK      bool            `json:"ok"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func (s *OverviewService) SetCache(cache OverviewCache) {
	if cache == nil {
		panic("missing overview cache")
	}
	s.shared = cache
}

type overviewEntry struct {
	data    any
	expires time.Time
}
type refreshWindow struct {
	count   int
	expires time.Time
}

func overviewKey(kind string, start, end time.Time) string {
	if kind == "summary" {
		return kind
	}
	if kind == "geo" {
		if start.IsZero() {
			return "geo:all"
		}
		kind = "geo:range"
	}
	return kind + ":" + start.In(tz.Beijing).Format(time.DateOnly) + ":" + end.In(tz.Beijing).Format(time.DateOnly)
}

func bound[V any](m map[string]V, limit int, expired func(V) bool) {
	if len(m) < limit {
		return
	}
	for k, v := range m {
		if expired(v) {
			delete(m, k)
		}
	}
	if len(m) >= limit {
		for k := range m {
			delete(m, k)
			break
		}
	}
}

const refreshPeriod = 10 * time.Second
const refreshBurst = 15

func (s *OverviewService) localAllow(key string, max int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	w := s.limits[key]
	if !now.Before(w.expires) {
		bound(s.limits, 256, func(v refreshWindow) bool { return !now.Before(v.expires) })
		w = refreshWindow{expires: now.Add(refreshPeriod)}
	}
	if w.count >= max {
		return false
	}
	w.count++
	s.limits[key] = w
	return true
}

func cacheFailed(ctx context.Context, op string) {
	slog.WarnContext(ctx, "概览共享缓存不可用，使用本地缓存", "operation", op)
}

type RefreshDecision int

const (
	RefreshAllowed RefreshDecision = iota
	RefreshCooldown
	RefreshLimited
)

func (s *OverviewService) AdmitRefresh(ctx context.Context, id int64, kind string, start, end time.Time) RefreshDecision {
	key := overviewKey(kind, start, end)
	var allowed bool
	var err error
	if s.shared != nil {
		allowed, err = s.shared.AllowAdminRefreshBurst(ctx, id, refreshPeriod, refreshBurst)
		if err != nil {
			cacheFailed(ctx, "burst")
		}
	}
	if s.shared == nil || err != nil {
		allowed = s.localAllow("user:"+strconv.FormatInt(id, 10), refreshBurst)
	}
	if !allowed {
		return RefreshLimited
	}
	if s.shared != nil && err == nil {
		allowed, err = s.shared.AllowRefresh(ctx, key, refreshPeriod)
		if err != nil {
			cacheFailed(ctx, "refresh")
		}
	}
	if s.shared == nil || err != nil {
		allowed = s.localAllow(key, 1)
	}
	if !allowed {
		return RefreshCooldown
	}
	return RefreshAllowed
}

func (s *OverviewService) remember(key string, data any, expires time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if old, ok := s.cache[key]; ok {
		if data == nil && old.data != nil && now.Before(old.expires) {
			return
		}
	} else {
		bound(s.cache, 128, func(e overviewEntry) bool { return !now.Before(e.expires) })
	}
	s.cache[key] = overviewEntry{data, expires}
}

func cachedOverview[T any](ctx context.Context, s *OverviewService, key string) (T, bool, error) {
	var zero T
	now := time.Now()
	if s.shared != nil {
		entry, ttl, err := s.shared.Get(ctx, key)
		if err == nil {
			if entry == nil {
				return zero, false, nil
			}
			if !entry.OK {
				s.remember(key, nil, now.Add(ttl))
				return zero, false, ErrOverviewTemporarilyUnavailable
			}
			var data T
			if json.Unmarshal(entry.Payload, &data) == nil {
				s.remember(key, data, now.Add(ttl))
				return data, true, nil
			}
		}
		cacheFailed(ctx, "get")
	}
	s.mu.Lock()
	e := s.cache[key]
	s.mu.Unlock()
	if !now.Before(e.expires) {
		return zero, false, nil
	}
	if e.data == nil {
		return zero, false, ErrOverviewTemporarilyUnavailable
	}
	return e.data.(T), true, nil
}

func loadOverview[T any](ctx context.Context, s *OverviewService, key string, ttl time.Duration, refresh bool, query func(context.Context) (T, error)) (T, error) {
	// Serve existing snapshots immediately, even while a refresh is in flight.
	if !refresh {
		if data, hit, err := cachedOverview[T](ctx, s, key); hit || err != nil {
			return data, err
		}
	}
	value, err, _ := s.group.Do(key, func() (any, error) {
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		cached, hit, err := cachedOverview[T](shared, s, key)
		if err != nil || (!refresh && hit) {
			return cached, err
		}
		data, err := query(shared)
		if err != nil {
			if !hit {
				const negativeTTL = 5 * time.Second
				s.remember(key, nil, time.Now().Add(negativeTTL))
				if s.shared != nil && s.shared.SetNegative(context.WithoutCancel(shared), key, negativeTTL) != nil {
					cacheFailed(ctx, "negative")
				}
			}
			return nil, err
		}
		s.remember(key, data, time.Now().Add(ttl))
		if s.shared != nil {
			payload, err := json.Marshal(data)
			if err != nil || s.shared.Set(shared, key, payload, ttl) != nil {
				cacheFailed(ctx, "set")
			}
		}
		return data, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value.(T), nil
}

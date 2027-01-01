// Package featureusage batches approximate usage counters off the request path.
package featureusage

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"thing-connect/internal/tz"
)

const (
	AITalk     = "ai_talk"
	VoIPCall   = "voip_call"
	DeviceCall = "device_call"
	maxDays    = 366
)

type Store interface {
	AddDailyUsage(context.Context, string, map[int64]uint64) error
}

// Counter aggregates usage for one service. Day is the Unix day after applying Beijing's offset.
type Counter struct {
	mu           sync.Mutex
	days         map[int64]uint64
	events       int
	trigger      chan struct{}
	key          string
	store        Store
	dropped      int64
	oldest       time.Time
	writingSince time.Time
	writing      int64
}

func New(key string, store Store) *Counter {
	if store == nil || (key != AITalk && key != VoIPCall && key != DeviceCall) {
		panic("invalid feature usage configuration")
	}
	return &Counter{store: store, key: key, days: make(map[int64]uint64), trigger: make(chan struct{}, 1)}
}
func (c *Counter) Record() {
	now := time.Now()
	day := tz.BeijingDayIndex(now)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.days) >= maxDays && c.days[day] == 0 {
		c.dropped++
		return
	}
	if c.oldest.IsZero() {
		c.oldest = now
	}
	c.days[day]++
	c.events++
	if c.events == 100 {
		select {
		case c.trigger <- struct{}{}:
		default:
		}
	}
}

func (c *Counter) oldestPending() time.Time {
	if !c.writingSince.IsZero() {
		return c.writingSince
	}
	return c.oldest
}

func (c *Counter) Metrics() map[string]int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	var age int64
	pending := c.writing
	if oldest := c.oldestPending(); !oldest.IsZero() {
		age = now.Sub(oldest).Milliseconds()
	}
	for _, n := range c.days {
		pending += int64(n)
	}
	return map[string]int64{"usage_pending": pending, "usage_oldest_pending_age_ms": age, "usage_backlog_measured_at_ms": now.UnixMilli(), "usage_dropped": c.dropped}
}

func (c *Counter) flush(parent context.Context) bool {
	c.mu.Lock()
	if len(c.days) == 0 {
		c.mu.Unlock()
		return true
	}
	batch, oldest := c.days, c.oldest
	c.writingSince = oldest
	for _, n := range batch {
		c.writing += int64(n)
	}
	c.days = make(map[int64]uint64)
	c.events = 0
	c.oldest = time.Time{}
	c.mu.Unlock()

	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	err := c.store.AddDailyUsage(ctx, c.key, batch)
	c.mu.Lock()
	c.writingSince = time.Time{}
	c.writing = 0
	if err != nil {
		for day, n := range batch {
			if len(c.days) >= maxDays && c.days[day] == 0 {
				c.dropped += int64(n)
				continue
			}
			c.days[day] += n
		}
		c.oldest = oldest
		c.mu.Unlock()
		slog.Warn("usage flush failed", "feature", c.key, "err", err)
		return false
	}
	c.mu.Unlock()
	return true
}

func (c *Counter) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	wake := c.trigger
	for {
		select {
		case <-ctx.Done():
			c.flush(context.Background())
			return
		case <-ticker.C:
		case <-wake:
		}
		if c.flush(ctx) {
			wake = c.trigger
		} else {
			wake = nil
		}
	}
}

func (c *Counter) Health(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if oldest := c.oldestPending(); !oldest.IsZero() && time.Since(oldest) > time.Minute {
		return errors.New("usage pending over one minute")
	}
	return nil
}

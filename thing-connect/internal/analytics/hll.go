package analytics

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"thing-connect/internal/tz"
)

type HLLStore interface {
	AddMembers(context.Context, map[string][]string) error
}

const (
	maxSeen    = 200000
	maxMembers = 16384
)

type member struct{ key, id string }

type hllBuffer struct {
	mu                      sync.Mutex
	store                   HLLStore
	today, cutoff           string
	seenToday               map[member]struct{}
	pending                 map[string]map[string]struct{}
	size, dropped, failures int64
	wake                    chan struct{}
}

func newHLL(store HLLStore) *hllBuffer {
	return &hllBuffer{store: store, seenToday: make(map[member]struct{}), pending: make(map[string]map[string]struct{}), wake: make(chan struct{}, 1)}
}

func (c *Collector) RecordActiveDevice(id string) {
	if id != "" && !strings.HasPrefix(id, "tmp_") {
		c.hll.add(time.Now(), id, "dau:device")
	}
}

func (c *Collector) RecordActiveUser(id int64) {
	if id > 0 {
		c.hll.add(time.Now(), strconv.FormatInt(id, 10), "dau:user")
	}
}

func (c *Collector) RecordUserLogin(id int64) {
	if id > 0 {
		c.hll.add(time.Now(), strconv.FormatInt(id, 10), "login:user", "dau:user")
	}
}

func (h *hllBuffer) rotate(now time.Time) string {
	t := now.In(tz.Beijing)
	day := t.Format(time.DateOnly)
	if day > h.today {
		h.today = day
		clear(h.seenToday)
		h.cutoff = t.AddDate(0, 0, -2).Format(time.DateOnly)
		for k, set := range h.pending {
			if k[len(k)-len(time.DateOnly):] < h.cutoff {
				h.dropped += int64(len(set))
				h.size -= int64(len(set))
				delete(h.pending, k)
			}
		}
	}
	return day
}

func (h *hllBuffer) add(now time.Time, id string, keys ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	day := h.rotate(now)
	if day < h.cutoff {
		h.dropped += int64(len(keys))
		return
	}
	for _, key := range keys {
		m := member{key, id}
		if _, ok := h.seenToday[m]; ok && day == h.today {
			continue
		}
		k := key + ":" + day
		set := h.pending[k]
		if _, ok := set[id]; ok {
			continue
		}
		if len(set) >= maxMembers {
			h.dropped++
			continue
		}
		if set == nil {
			set = make(map[string]struct{})
			h.pending[k] = set
		}
		set[id] = struct{}{}
		if day == h.today && len(h.seenToday) < maxSeen {
			h.seenToday[m] = struct{}{}
		}
		h.size++
		if h.size%256 == 0 {
			signal(h.wake)
		}
	}
}

func (h *hllBuffer) metrics() map[string]int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return map[string]int64{"analytics_hll_pending": h.size, "analytics_hll_dropped_total": h.dropped, "analytics_hll_failures_total": h.failures}
}

// Keep in-flight members in the bounded sets. On success acknowledge only
// the snapshot. PFADD can safely replay a partially executed pipeline.
func (h *hllBuffer) flush(parent context.Context) bool {
	h.mu.Lock()
	h.rotate(time.Now())
	batch := make(map[string][]string, len(h.pending))
	for k, set := range h.pending {
		ids := make([]string, 0, len(set))
		for id := range set {
			ids = append(ids, id)
		}
		batch[k] = ids
	}
	h.mu.Unlock()
	if len(batch) == 0 {
		return true
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	err := h.store.AddMembers(ctx, batch)
	cancel()
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		h.failures++
		return false
	}
	for k, ids := range batch {
		set := h.pending[k]
		if set == nil {
			continue
		}
		for _, id := range ids {
			delete(set, id)
		}
		h.size -= int64(len(ids))
		if len(set) == 0 {
			delete(h.pending, k)
		}
	}
	return true
}

func (h *hllBuffer) run(ctx context.Context) {
	delay := time.Second
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	wake := h.wake
	for {
		select {
		case <-ctx.Done():
			if !h.flush(context.Background()) {
				slog.Warn("analytics HLL shutdown flush failed")
			}
			return
		case <-wake:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}
		if h.flush(ctx) {
			delay = time.Second
			wake = h.wake
			timer.Reset(5 * time.Second)
		} else {
			wake = nil
			timer.Reset(delay)
			delay = min(delay*2, 30*time.Second)
		}
	}
}

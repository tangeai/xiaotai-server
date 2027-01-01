package analytics

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"

	"thing-connect/internal/tz"
)

// 5 placeholders per row, below MySQL's 65535 parameter limit.
const maxRows = 8192

type Key struct{ Date, Feature, DimKey, DimVal string }

type Row struct {
	Key
	Count uint64
}

type FlushBatch struct {
	BatchID, Service string
	Oldest           time.Time
	Rows             []Row
	events           int64
}

// CounterStore applies the immutable, primary-key ordered rows once per BatchID.
type CounterStore interface {
	ApplyBatch(context.Context, FlushBatch) error
}

type Collector struct {
	service                   string
	store                     CounterStore
	hll                       *hllBuffer
	wake                      chan struct{}
	mu                        sync.Mutex
	pending                   map[Key]uint64
	events, dropped, failures int64
	oldest, lastWarning       time.Time
	frozen                    *FlushBatch
}

func New(service string, store CounterStore, hll HLLStore) *Collector {
	if service == "" || len(service) > 32 || store == nil || hll == nil {
		panic("invalid analytics dependencies")
	}
	return &Collector{service: service, store: store, hll: newHLL(hll), wake: make(chan struct{}, 1), pending: make(map[Key]uint64)}
}

func signal(wake chan struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (c *Collector) Record(feature, subject string, dims ...Dim) {
	now := time.Now()
	date := now.In(tz.Beijing).Format(time.DateOnly)
	total := Key{Date: date, Feature: feature}
	accepted := valid(feature, dims)
	c.mu.Lock()
	if !accepted || !c.hasCapacity(total, dims) {
		c.dropped++
		warn := now.Sub(c.lastWarning) >= time.Minute
		if warn {
			c.lastWarning = now
		}
		c.mu.Unlock()
		if warn {
			slog.Warn("analytics event rejected")
		}
		return
	}
	if c.events == 0 {
		c.oldest = now
	}
	c.events++
	c.pending[total]++
	for _, d := range dims {
		c.pending[Key{date, feature, d.Key, d.Val}]++
	}
	if c.events == 100 {
		signal(c.wake)
	}
	c.mu.Unlock()
	if subject != "" {
		c.hll.add(now, subject, "feat:"+feature)
	}
}

// Admit the total and all dimensions together, even near the buffer limit.
func (c *Collector) hasCapacity(total Key, dims []Dim) bool {
	n := len(c.pending)
	if n+1+len(dims) <= maxRows {
		return true
	}
	if c.pending[total] == 0 {
		n++
	}
	for _, d := range dims {
		if c.pending[Key{total.Date, total.Feature, d.Key, d.Val}] == 0 {
			n++
		}
	}
	return n <= maxRows
}

func (c *Collector) oldestPending() time.Time {
	if c.frozen != nil {
		return c.frozen.Oldest
	}
	return c.oldest
}

func (c *Collector) Health(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.oldestPending(); !t.IsZero() && time.Since(t) > time.Minute {
		return errors.New("analytics pending over one minute")
	}
	return nil
}

func (c *Collector) Metrics() map[string]int64 {
	m := c.hll.metrics()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	n := c.events
	if c.frozen != nil {
		n += c.frozen.events
	}
	var age int64
	if t := c.oldestPending(); !t.IsZero() {
		age = max(0, now.Sub(t).Milliseconds())
	}
	m["analytics_pending"] = n
	m["analytics_oldest_pending_age_ms"] = age
	m["analytics_backlog_measured_at_ms"] = now.UnixMilli()
	m["analytics_dropped_total"] = c.dropped
	m["analytics_flush_failures_total"] = c.failures
	return m
}

// Only the counter worker freezes or acknowledges batches. Producers always
// write to pending, including while a commit result is unknown.
func (c *Collector) freeze() (*FlushBatch, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.frozen != nil || c.events == 0 {
		return c.frozen, nil
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	b := &FlushBatch{BatchID: hex.EncodeToString(id[:]), Service: c.service, Oldest: c.oldest, events: c.events, Rows: make([]Row, 0, len(c.pending))}
	for k, n := range c.pending {
		b.Rows = append(b.Rows, Row{k, n})
	}
	sort.Slice(b.Rows, func(i, j int) bool {
		a, b := b.Rows[i], b.Rows[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if a.Feature != b.Feature {
			return a.Feature < b.Feature
		}
		if a.DimKey != b.DimKey {
			return a.DimKey < b.DimKey
		}
		return a.DimVal < b.DimVal
	})
	c.frozen = b
	clear(c.pending)
	c.events = 0
	c.oldest = time.Time{}
	return b, nil
}

func (c *Collector) flush(parent context.Context) bool {
	b, err := c.freeze()
	if err == nil {
		if b == nil {
			return true
		}
		ctx, cancel := context.WithTimeout(parent, 3*time.Second)
		err = c.store.ApplyBatch(ctx, *b)
		cancel()
	}
	c.mu.Lock()
	if err != nil {
		c.failures++
		c.mu.Unlock()
		slog.Warn("analytics counter flush failed")
		return false
	}
	c.frozen = nil
	c.mu.Unlock()
	return true
}

func (c *Collector) Run(ctx context.Context) {
	done := make(chan struct{})
	go func() { defer close(done); c.hll.run(ctx) }()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	wake := c.wake
	for {
		select {
		case <-ctx.Done():
			// Replay any uncertain commit before draining the independent live buffer.
			if c.flush(context.Background()) {
				c.flush(context.Background())
			}
			<-done
			return
		case <-wake:
		case <-ticker.C:
		}
		if c.flush(ctx) {
			wake = c.wake
		} else {
			wake = nil
		}
	}
}

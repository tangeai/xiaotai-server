package analytics

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"thing-connect/internal/tz"
)

const (
	maxRows       = 8192
	maxDeviceRows = 16384
)

type DeviceKey struct{ Date, Feature, DeviceID string }
type DeviceRow struct {
	DeviceKey
	Count uint64
}

type Key struct{ Date, Feature, DimKey, DimVal string }

type Row struct {
	Key
	Count uint64
}

type FlushBatch struct {
	DeviceRows       []DeviceRow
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
	devicePending             map[DeviceKey]uint64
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
	return &Collector{
		service: service, store: store, hll: newHLL(hll), wake: make(chan struct{}, 1),
		pending: make(map[Key]uint64), devicePending: make(map[DeviceKey]uint64),
	}
}

func signal(wake chan struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (c *Collector) Record(feature, deviceID string, dims ...Dim) {
	c.record(feature, deviceID, dims, false)
}

// RecordDeviceOnly counts a participant without counting a second call.
func (c *Collector) RecordDeviceOnly(feature, deviceID string) {
	c.record(feature, deviceID, nil, true)
}

func (c *Collector) record(feature, deviceID string, dims []Dim, deviceOnly bool) {
	now := time.Now()
	date := now.In(tz.Beijing).Format(time.DateOnly)
	total := Key{Date: date, Feature: feature}
	device := DeviceKey{date, feature, deviceID}
	accepted := valid(feature, dims) && len(deviceID) <= 64 && !strings.HasPrefix(deviceID, "tmp_") && utf8.ValidString(deviceID) && (!deviceOnly || deviceID != "")
	c.mu.Lock()
	if !accepted || !c.hasCapacity(total, dims, device, deviceOnly) {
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
	if deviceID != "" {
		c.devicePending[device]++
	}
	if !deviceOnly {
		c.pending[total]++
		for _, d := range dims {
			c.pending[Key{date, feature, d.Key, d.Val}]++
		}
	}
	if c.events == 100 || len(c.devicePending) == 500 {
		signal(c.wake)
	}
	c.mu.Unlock()
}

// Admit the device, total and dimensions together, even near either limit.
func (c *Collector) hasCapacity(total Key, dims []Dim, device DeviceKey, deviceOnly bool) bool {
	if device.DeviceID != "" && len(c.devicePending) >= maxDeviceRows && c.devicePending[device] == 0 {
		return false
	}
	if deviceOnly {
		return true
	}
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
	b.DeviceRows = make([]DeviceRow, 0, len(c.devicePending))
	for k, n := range c.devicePending {
		b.DeviceRows = append(b.DeviceRows, DeviceRow{k, n})
	}
	sort.Slice(b.DeviceRows, func(i, j int) bool {
		x, y := b.DeviceRows[i], b.DeviceRows[j]
		if x.Date != y.Date {
			return x.Date < y.Date
		}
		if x.Feature != y.Feature {
			return x.Feature < y.Feature
		}
		return x.DeviceID < y.DeviceID
	})
	clear(c.devicePending)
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
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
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
	if c.events >= 100 {
		signal(c.wake)
	}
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

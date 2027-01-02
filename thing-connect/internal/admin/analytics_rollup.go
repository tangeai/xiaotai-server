package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"thing-connect/internal/tz"
)

type ActivityCounts struct {
	Users         *int64 `json:"dau_users"`
	WeeklyUsers   *int64 `json:"wau_users"`
	Logins        *int64 `json:"login_users_1d"`
	WeeklyLogins  *int64 `json:"login_users_7d"`
	Devices       *int64 `json:"dau_devices"`
	WeeklyDevices *int64 `json:"wau_devices"`
}

type ActivityReader interface {
	Activity(context.Context, time.Time, int) ActivityCounts
}

type RollupLease struct {
	Date, Worker string
	Attempt      int64
}

var ErrRollupBusy = errors.New("date already claimed, retry after current worker finishes")
var ErrRollupLease = errors.New("analytics rollup lease lost")

type BindingDay struct {
	BoundDevices, Owners, Binds, Unbinds int
	Boards                               map[string]int
}

type GeoBucket struct {
	Scope, Subject, Kind string
	GeoPlace
}

type RollupDay struct {
	Start                        time.Time
	Recent, PushAvailable, Final bool
	BindingDay
	ActivityCounts
	Geo map[GeoBucket]int
}

// RollupStore publishes all projections and the completion checkpoint atomically,
// conditional on the still-live lease generation.
type RollupStore interface {
	Finalized(context.Context, string, string) (map[string]bool, error)
	TodayBindings(context.Context, time.Time) (BindingDay, error)
	StreamBindings(context.Context, time.Time, func(BindingEvent, int64)) error
	// ClaimDay returns false,nil for an already finalized date and ErrRollupBusy for a live lease.
	ClaimDay(context.Context, string, string, string, bool) (RollupLease, bool, error)
	RenewDay(context.Context, RollupLease) error
	CommitDay(context.Context, RollupLease, RollupDay) error
	FailDay(context.Context, RollupLease, string) error
	Locations(context.Context, time.Time, time.Time) ([]IPCount, error)
	CleanBatches(context.Context) error
}

type AnalyticsRollup struct {
	store    RollupStore
	activity ActivityReader
	locator  OverviewLocator
	worker   string
}

func NewAnalyticsRollup(store RollupStore, activity ActivityReader, locator OverviewLocator) *AnalyticsRollup {
	if store == nil || activity == nil || locator == nil {
		panic("missing rollup dependency")
	}
	return &AnalyticsRollup{store, activity, locator, uuid.NewString()}
}

func (r *AnalyticsRollup) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	// Keep today's refresh and midnight close independent of long catch-up passes.
	for _, mode := range []string{"today_refresh", "daily_t1", "catchup"} {
		wg.Add(1)
		go func(mode string) {
			defer wg.Done()
			for ctx.Err() == nil {
				now := time.Now()
				today := tz.StartOfBeijingDay(now)
				from, to := today, today
				delay := 10 * time.Minute
				switch mode {
				case "daily_t1":
					next := today.Add(5 * time.Minute)
					if !next.After(now) {
						next = next.AddDate(0, 0, 1)
					}
					if !waitRollup(ctx, time.Until(next)) {
						return
					}
					today = tz.StartOfBeijingDay(time.Now())
					from = today.AddDate(0, 0, -1)
					to = from
				case "catchup":
					from = today.AddDate(0, 0, -30)
					to = today.AddDate(0, 0, -1)
					if now.Before(today.Add(5 * time.Minute)) {
						to = to.AddDate(0, 0, -1)
					}
					delay = time.Hour
				}
				if err := r.runRange(ctx, from, to, today, false, false); err != nil && ctx.Err() == nil {
					slog.Error("analytics rollup failed", "mode", mode, "error", err)
				}
				if mode != "daily_t1" && !waitRollup(ctx, delay-time.Since(now)) {
					return
				}
			}
		}(mode)
	}
}

func waitRollup(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (r *AnalyticsRollup) Backfill(ctx context.Context, from, to string, force bool) error {
	today := tz.StartOfBeijingDay(time.Now())
	first, err := time.ParseInLocation(time.DateOnly, from, tz.Beijing)
	if err != nil || first.Year() < 1000 {
		return errors.New("invalid analytics-backfill-from")
	}
	last := today.AddDate(0, 0, -1)
	if to != "" {
		last, err = time.ParseInLocation(time.DateOnly, to, tz.Beijing)
	}
	if err != nil || last.Before(first) || !last.Before(today) {
		return errors.New("expected from <= to <= yesterday (Beijing)")
	}
	return r.runRange(ctx, first, last, today, force, true)
}

func (r *AnalyticsRollup) runRange(ctx context.Context, from, to, today time.Time, force, cli bool) error {
	var done map[string]bool
	if !force {
		var err error
		done, err = r.store.Finalized(ctx, from.Format(time.DateOnly), to.Format(time.DateOnly))
		if err != nil {
			return err
		}
	}
	var days []time.Time
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if !done[d.Format(time.DateOnly)] {
			days = append(days, d)
		}
	}
	if len(days) == 0 {
		return nil
	}
	var bindings []BindingDay
	var failures error
	for i, d := range days {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		age := int(today.Sub(d) / (24 * time.Hour))
		day := RollupDay{Start: d, Recent: age <= 1, PushAvailable: age <= 6, Final: age > 0}
		mode := "backfill"
		if age == 0 {
			mode = "today_refresh"
		} else if age == 1 && !cli {
			mode = "daily_t1"
		}
		lease, claimed, err := r.store.ClaimDay(ctx, d.Format(time.DateOnly), r.worker, mode, force)
		if err == nil && claimed {
			err = r.withLease(ctx, lease, func(ctx context.Context) error {
				if from.Equal(today) && to.Equal(today) {
					// CommitDay builds recent hardware dimensions from current devices.
					current, err := r.store.TodayBindings(ctx, today)
					if err != nil {
						return err
					}
					bindings = []BindingDay{current}
				} else if bindings == nil {
					result, err := r.replay(ctx, days)
					if err != nil {
						return err
					}
					bindings = result
				}
				day.BindingDay = bindings[i]
				day.ActivityCounts = r.activity.Activity(ctx, day.Start, age)
				if day.Recent && r.locator.Available() {
					geo, err := r.geo(ctx, day.Start)
					if err != nil {
						return err
					}
					day.Geo = geo
				}
				return r.store.CommitDay(ctx, lease, day)
			})
			if err == nil && age == 1 {
				err = r.store.CleanBatches(ctx)
			}
		} else if !cli && errors.Is(err, ErrRollupBusy) {
			continue
		}
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("%s: %w", d.Format(time.DateOnly), err))
			if cli || claimed && bindings == nil {
				break
			}
		}
	}
	return failures
}

// Retain only active devices and the requested daily aggregates. Close the
// streaming cursor before starting any write transaction (even with a small pool).
func (r *AnalyticsRollup) replay(ctx context.Context, days []time.Time) ([]BindingDay, error) {
	active := map[string]int64{}
	owners := map[int64]int{}
	boards := map[string]int{}
	out := make([]BindingDay, len(days))
	i := 0
	advance := func(at time.Time) {
		for i < len(days) && !at.Before(days[i].AddDate(0, 0, 1)) {
			out[i].BoundDevices = len(active)
			out[i].Owners = len(owners)
			out[i].Boards = maps.Clone(boards)
			i++
		}
	}
	end := days[len(days)-1].AddDate(0, 0, 1)
	err := r.store.StreamBindings(ctx, end, func(e BindingEvent, user int64) {
		advance(e.At)
		if e.Action != 1 && e.Action != 2 {
			return
		}
		if i < len(days) && !e.At.Before(days[i]) {
			if e.Action == 1 {
				out[i].Binds++
			} else {
				out[i].Unbinds++
			}
		}
		board := reported(e.Board)
		if old, ok := active[e.Device]; ok {
			delete(active, e.Device)
			owners[old]--
			if owners[old] == 0 {
				delete(owners, old)
			}
			boards[board]--
			if boards[board] == 0 {
				delete(boards, board)
			}
		}
		if e.Action == 1 {
			active[e.Device] = user
			owners[user]++
			boards[board]++
		}
	})
	advance(end)
	return out, err
}

func (r *AnalyticsRollup) withLease(parent context.Context, lease RollupLease, work func(context.Context) error) error {
	ctx, cancel := context.WithCancel(parent)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(90 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				renew, stop := context.WithTimeout(ctx, 10*time.Second)
				err := r.store.RenewDay(renew, lease)
				stop()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	err := work(ctx)
	cancel()
	<-stopped
	if err != nil {
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		// Never persist raw driver messages, SQL, IP addresses or device identifiers.
		summary := fmt.Sprintf("daily aggregation failed (%T)", err)
		if errors.Is(err, context.Canceled) {
			summary = "aggregation canceled or lease renewal failed"
		}
		return errors.Join(err, r.store.FailDay(cleanup, lease, summary))
	}
	return nil
}

func (r *AnalyticsRollup) geo(ctx context.Context, day time.Time) (map[GeoBucket]int, error) {
	buckets := map[GeoBucket]int{}
	for _, scope := range []string{"eod", "new"} {
		var start, end time.Time
		if scope == "new" {
			start = day
			end = day.AddDate(0, 0, 1)
		}
		rows, err := r.store.Locations(ctx, start, end)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			p := r.locator.Locate(row.IP)
			kind := regionKind(p)
			if p.Province != "" {
				p.Country = ""
			} else {
				p.City = ""
			}
			if row.Users > 0 {
				buckets[GeoBucket{scope, "user", kind, p}] += row.Users
			}
			if row.Devices > 0 {
				buckets[GeoBucket{scope, "device", kind, p}] += row.Devices
			}
		}
	}
	return buckets, nil
}

type HardwareDay struct {
	Counts                   map[[2]string]int
	Latest, Progress, Failed int
}

func (h *HardwareDay) Add(d OverviewDevice) {
	if h.Counts == nil {
		h.Counts = map[[2]string]int{}
	}
	h.Counts[[2]string{"board", reported(d.Board)}]++
	h.Counts[[2]string{"chip", strings.ToUpper(reported(d.Chip))}]++
	h.Counts[[2]string{"firmware", reported(d.Firmware)}]++
	h.Counts[[2]string{"ota_status", reported(d.Status)}]++
	switch d.Status {
	case "failed", "rolled_back":
		h.Failed++
	case "downloading", "verifying", "rebooting":
		h.Progress++
	}
	if d.Latest {
		h.Latest++
	}
}

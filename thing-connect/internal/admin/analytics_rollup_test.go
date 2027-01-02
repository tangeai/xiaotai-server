package admin

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"thing-connect/internal/tz"
)

type rollupProbe struct {
	RollupStore
	scans      int
	todayReads int
	todayErr   error
	commits    []RollupDay
	failure    string
}

func (p *rollupProbe) TodayBindings(context.Context, time.Time) (BindingDay, error) {
	p.todayReads++
	return BindingDay{BoundDevices: 7, Owners: 3, Binds: 2, Unbinds: 1}, p.todayErr
}

func TestTodayRefreshOnly(t *testing.T) {
	today := time.Date(2025, 1, 3, 0, 0, 0, 0, tz.Beijing)
	yesterday := today.AddDate(0, 0, -1)
	ctx := context.Background()
	p := new(rollupProbe)
	r := NewAnalyticsRollup(p, p, p)
	if err := r.runRange(ctx, today, today, today, false, false); err != nil {
		t.Fatal(err)
	}
	if p.scans != 0 || p.todayReads != 1 || len(p.commits) != 1 {
		t.Fatal(p)
	}
	d := p.commits[0]
	if d.Final || !d.Recent || d.BoundDevices != 7 || d.Owners != 3 || d.Binds != 2 || d.Unbinds != 1 {
		t.Fatal(d)
	}
	// Yesterday is finalized. Filtering to one outstanding day must not
	// turn a range into a today-only request.
	if err := r.runRange(ctx, yesterday, today, today, false, false); err != nil {
		t.Fatal(err)
	}
	if err := r.runRange(ctx, yesterday, yesterday, today, true, false); err != nil {
		t.Fatal(err)
	}
	if p.scans != 2 || p.todayReads != 1 || len(p.commits) != 3 {
		t.Fatal(p)
	}
	p.todayErr = errors.New("private query failure")
	err := r.runRange(ctx, today, today, today, false, false)
	if !errors.Is(err, p.todayErr) || p.failure == "" || strings.Contains(p.failure, "private") || p.scans != 2 || len(p.commits) != 3 {
		t.Fatal(err, p)
	}
}

func (p *rollupProbe) Finalized(context.Context, string, string) (map[string]bool, error) {
	return map[string]bool{"2025-01-02": true}, nil
}
func (p *rollupProbe) StreamBindings(_ context.Context, end time.Time, visit func(BindingEvent, int64)) error {
	p.scans++
	for _, e := range []struct {
		offset, action int
		device         string
		user           int64
	}{
		{-10, 1, "a", 1}, {-8, 1, "a", 2}, {-7, 1, "b", 2}, {-2, 2, "b", 2}, {-1, 2, "a", 2},
	} {
		visit(BindingEvent{Device: e.device, Board: "X", At: end.AddDate(0, 0, e.offset), Action: e.action}, e.user)
	}
	return nil
}
func (p *rollupProbe) ClaimDay(_ context.Context, date, worker, mode string, force bool) (RollupLease, bool, error) {
	return RollupLease{date, worker, 1}, true, nil
}
func (p *rollupProbe) CommitDay(_ context.Context, l RollupLease, d RollupDay) error {
	p.commits = append(p.commits, d)
	return nil
}
func (p *rollupProbe) CleanBatches(context.Context) error { return nil }
func (p *rollupProbe) Activity(context.Context, time.Time, int) ActivityCounts {
	return ActivityCounts{}
}
func (p *rollupProbe) Available() bool        { return false }
func (p *rollupProbe) Locate(string) GeoPlace { return GeoPlace{} }
func (p *rollupProbe) FailDay(_ context.Context, l RollupLease, msg string) error {
	p.failure = msg
	return nil
}

func TestAnalyticsRange(t *testing.T) {
	p := new(rollupProbe)
	r := NewAnalyticsRollup(p, p, p)
	ctx := context.Background()
	for _, dates := range [][2]string{{"", ""}, {"2025-02-29", ""}, {"2025-10-01", "2025-09-30"}, {tz.StartOfBeijingDay(time.Now()).Format(time.DateOnly), ""}} {
		if r.Backfill(ctx, dates[0], dates[1], false) == nil {
			t.Fatal(dates)
		}
	}
	today := time.Date(2025, 1, 9, 0, 0, 0, 0, tz.Beijing)
	if err := r.runRange(ctx, today.AddDate(0, 0, -8), today, today, false, false); err != nil {
		t.Fatal(err)
	}
	if p.scans != 1 || len(p.commits) != 8 {
		t.Fatal(p.scans, p.commits)
	}
	for i, d := range p.commits {
		if d.PushAvailable != (i >= 1) || d.Recent != (i >= 6) || d.Final != (i != 7) {
			t.Fatal(i, d)
		}
	}
	d := p.commits[1]
	if d.Start.Day() != 3 || d.Owners != 1 || d.BoundDevices != 2 || d.Binds != 1 || d.Boards["X"] != 2 || len(p.commits[7].Boards) != 0 {
		t.Fatal(p.commits)
	}
	if err := r.withLease(ctx, RollupLease{}, func(context.Context) error { return errors.New("secret value") }); err == nil || p.failure == "" || strings.Contains(p.failure, "secret") {
		t.Fatal(err, p.failure)
	}
}

type blockingRollup struct {
	*rollupProbe
	started chan struct{}
}

func (p *blockingRollup) Finalized(ctx context.Context, from, to string) (map[string]bool, error) {
	p.started <- struct{}{}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestRollupStop(t *testing.T) {
	p := &blockingRollup{new(rollupProbe), make(chan struct{}, 2)}
	r := NewAnalyticsRollup(p, p, p)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); r.Run(ctx) }()
	for i := 0; i < 2; i++ {
		select {
		case <-p.started:
		case <-time.After(3 * time.Second):
			t.Fatal("startup catch-up or refresh did not start")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown blocked")
	}
}

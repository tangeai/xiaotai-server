package admin

import (
	"context"
	"time"

	"thing-connect/internal/tz"
)

type UsageCounts struct {
	AI          uint64 `json:"ai_talk"`
	VoIP        uint64 `json:"voip_call"`
	Recognition uint64 `json:"ai_recognition"`
	Call        uint64 `json:"device_call"`
	Rooms       uint64 `json:"multi_intercom"`
}

func (u *UsageCounts) add(v UsageCounts) {
	u.AI += v.AI
	u.VoIP += v.VoIP
	u.Recognition += v.Recognition
	u.Call += v.Call
	u.Rooms += v.Rooms
}

type BindingEvent struct {
	Device, Board string
	Action        int
	At            time.Time
}
type OverviewHistory struct {
	Users map[time.Time]int
	Usage map[time.Time]UsageCounts
	Since *string
}
type OverviewWeek struct {
	Start     string      `json:"start_date"`
	End       string      `json:"end_date"`
	Truncated bool        `json:"truncated"`
	New       int         `json:"new_users"`
	Change    *float64    `json:"new_users_wow"`
	Binds     int         `json:"weekly_binds"`
	Unbinds   int         `json:"weekly_unbinds"`
	Bound     int         `json:"cumulative_bound_devices"`
	Boards    []Breakdown `json:"board_models"`
	UsageCounts
}
type WeeklyOverview struct {
	Weeks  []OverviewWeek `json:"weeks"`
	Since  *string        `json:"usage_since"`
	Totals UsageCounts    `json:"totals"`
}

func (s *OverviewService) Weekly(ctx context.Context, start, end time.Time, refresh bool) (WeeklyOverview, error) {
	start, end = start.In(tz.Beijing), end.In(tz.Beijing)
	return loadOverview(ctx, s, overviewKey("weekly", start, end), time.Minute, refresh, func(ctx context.Context) (WeeklyOverview, error) {
		var out WeeklyOverview
		var ends []time.Time
		for day := start; day.Before(end); {
			next := tz.StartOfBeijingWeek(day).AddDate(0, 0, 7)
			if next.After(end) {
				next = end
			}
			ends = append(ends, next)
			out.Weeks = append(out.Weeks, OverviewWeek{Start: day.Format(time.DateOnly), End: next.AddDate(0, 0, -1).Format(time.DateOnly), Truncated: next.Sub(day) != 7*24*time.Hour})
			day = next
		}

		// Stream ordered events. Close earlier buckets before applying a boundary event.
		active := map[string]string{}
		counts := map[string]int{}
		index := 0
		finish := func() {
			w := &out.Weeks[index]
			w.Bound = len(active)
			w.Boards = distribution(counts, w.Bound)
			index++
		}
		previous := tz.StartOfBeijingWeek(start).AddDate(0, 0, -7)
		history, err := s.store.History(ctx, previous, start, end, func(event BindingEvent) {
			for index < len(ends) && !event.At.Before(ends[index]) {
				finish()
			}
			if index == len(ends) {
				return
			}
			w := &out.Weeks[index]
			name, bound := active[event.Device]
			switch event.Action {
			case 1:
				if !event.At.Before(start) {
					w.Binds++
				}
				if !bound {
					name = reported(event.Board)
					active[event.Device] = name
					counts[name]++
				}
			case 2:
				if !event.At.Before(start) {
					w.Unbinds++
				}
				if bound {
					delete(active, event.Device)
					counts[name]--
					if counts[name] == 0 {
						delete(counts, name)
					}
				}
			}
		})
		if err != nil {
			return WeeklyOverview{}, err
		}
		out.Since = history.Since
		for index < len(ends) {
			finish()
		}
		prior := 0
		for day := previous; day.Before(previous.AddDate(0, 0, 7)); day = day.AddDate(0, 0, 1) {
			prior += history.Users[day]
		}
		day := start
		for i := range out.Weeks {
			w := &out.Weeks[i]
			for day.Before(ends[i]) {
				w.New += history.Users[day]
				w.add(history.Usage[day])
				day = day.AddDate(0, 0, 1)
			}
			w.Change = fraction(w.New-prior, prior)
			prior = w.New
			out.Totals.add(w.UsageCounts)
		}
		return out, nil
	})
}

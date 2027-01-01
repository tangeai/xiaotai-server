package admin

import (
	"context"
	"sort"
	"time"

	"thing-connect/internal/analytics"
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
type ReportWindow struct {
	Previous, Start, End, Today time.Time
	Ends                        []time.Time
	Refresh                     bool
}
type ReportDay struct {
	BindingDay
	WeeklyUsers, WeeklyDevices *int64
	PushOK, PushTotal          *int
	SMSOK, SMSTotal            int
}
type DeviceUsage map[string]*int
type ReportFeature struct {
	Key         string  `json:"key"`
	Label       string  `json:"label"`
	Unit        string  `json:"unit"`
	Category    string  `json:"category"`
	SubjectType string  `json:"subject_type"`
	Source      string  `json:"source"`
	SortOrder   int     `json:"sort_order"`
	Since       *string `json:"since"`
}
type OverviewHistory struct {
	Days             map[time.Time]*ReportDay
	SnapshotBindings bool
	CollectorSince   string
	Devices          map[time.Time]map[string]int
	TotalDevices     map[string]int
	Users            map[time.Time]int
	Usage            map[time.Time]UsageCounts
	Since            *string
}
type OverviewWeek struct {
	DeviceUsage   DeviceUsage `json:"device_usage"`
	WeeklyDevices *int64      `json:"wau_devices"`
	WeeklyUsers   *int64      `json:"wau_users"`
	PushOK        *int        `json:"push_accepted"`
	PushTotal     *int        `json:"push_terminal_total"`
	SMSOK         int         `json:"sms_accepted"`
	SMSTotal      int         `json:"sms_submitted_total"`
	Start         string      `json:"start_date"`
	End           string      `json:"end_date"`
	Truncated     bool        `json:"truncated"`
	New           int         `json:"new_users"`
	Change        *float64    `json:"new_users_wow"`
	Binds         int         `json:"weekly_binds"`
	Unbinds       int         `json:"weekly_unbinds"`
	Bound         int         `json:"cumulative_bound_devices"`
	Boards        []Breakdown `json:"board_models"`
	UsageCounts
}
type WeeklyOverview struct {
	Features     []ReportFeature `json:"features"`
	DeviceTotals DeviceUsage     `json:"device_usage_totals"`
	Weeks        []OverviewWeek  `json:"weeks"`
	Since        *string         `json:"usage_since"`
	Totals       UsageCounts     `json:"totals"`
}

func reportFeatures(since string) []ReportFeature {
	var out []ReportFeature
	for _, f := range analytics.Registry() {
		if f.Source == "collector" {
			f.Since = &since
		}
		out = append(out, ReportFeature{f.Key, f.Label, "台", f.Category, f.SubjectType, f.Source, f.SortOrder, f.Since})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SortOrder < out[j].SortOrder })
	return out
}

func deviceUsage(features []ReportFeature, counts map[string]int, end time.Time) DeviceUsage {
	result := DeviceUsage{}
	for _, f := range features {
		if f.Since != nil && end.Format(time.DateOnly) <= *f.Since {
			result[f.Key] = nil
			continue
		}
		n := counts[f.Key]
		result[f.Key] = &n
	}
	return result
}

func (w *OverviewWeek) addDay(d *ReportDay, snapshot, last bool) {
	if last {
		w.WeeklyDevices, w.WeeklyUsers = d.WeeklyDevices, d.WeeklyUsers
	}
	if snapshot {
		w.Binds += d.Binds
		w.Unbinds += d.Unbinds
		if last {
			w.Bound = d.BoundDevices
			w.Boards = distribution(d.Boards, w.Bound)
		}
	}
	if d.PushOK == nil || d.PushTotal == nil {
		w.PushOK, w.PushTotal = nil, nil
	} else if w.PushOK != nil {
		*w.PushOK += *d.PushOK
		*w.PushTotal += *d.PushTotal
	}
	w.SMSOK += d.SMSOK
	w.SMSTotal += d.SMSTotal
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
		history, err := s.store.Report(ctx, ReportWindow{previous, start, end, tz.StartOfBeijingDay(time.Now()), ends, refresh}, func(event BindingEvent) {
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
		out.Features = reportFeatures(history.CollectorSince)
		out.DeviceTotals = deviceUsage(out.Features, history.TotalDevices, end)
		for !history.SnapshotBindings && index < len(ends) {
			finish()
		}
		prior := 0
		for day := previous; day.Before(previous.AddDate(0, 0, 7)); day = day.AddDate(0, 0, 1) {
			prior += history.Users[day]
		}
		day := start
		for i := range out.Weeks {
			w := &out.Weeks[i]
			w.DeviceUsage = deviceUsage(out.Features, history.Devices[ends[i]], ends[i])
			w.PushOK, w.PushTotal = new(int), new(int)
			for day.Before(ends[i]) {
				if d := history.Days[day]; d != nil {
					w.addDay(d, history.SnapshotBindings, day.AddDate(0, 0, 1).Equal(ends[i]))
				}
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

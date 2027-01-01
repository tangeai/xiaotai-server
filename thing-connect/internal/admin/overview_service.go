package admin

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

var beijing = time.FixedZone("CST", 8*3600)

type OverviewStore interface {
	Snapshot(context.Context, time.Time, time.Time) (OverviewSnapshot, error)
	History(context.Context, time.Time, time.Time, time.Time, func(BindingEvent)) (OverviewHistory, error)
	Locations(context.Context, time.Time, time.Time) ([]IPCount, error)
}
type OverviewPresence interface {
	OnlineCount(context.Context, []string) (int, bool)
}
type OverviewLocator interface {
	Locate(string) GeoPlace
	Available() bool
}
type OverviewService struct {
	store    OverviewStore
	presence OverviewPresence
	locator  OverviewLocator
	mu       sync.Mutex
	cache    map[string]overviewEntry
	group    singleflight.Group
}
type overviewEntry struct {
	data    any
	expires time.Time
}

func NewOverviewService(store OverviewStore, presence OverviewPresence, locator OverviewLocator) *OverviewService {
	if store == nil || presence == nil || locator == nil {
		panic("missing overview dependency")
	}
	return &OverviewService{store: store, presence: presence, locator: locator, cache: make(map[string]overviewEntry)}
}

func loadOverview[T any](ctx context.Context, s *OverviewService, key string, ttl time.Duration, refresh bool, query func(context.Context) (T, error)) (T, error) {
	if !refresh {
		s.mu.Lock()
		cached := s.cache[key]
		s.mu.Unlock()
		if time.Now().Before(cached.expires) {
			return cached.data.(T), nil
		}
	}
	value, err, _ := s.group.Do(key, func() (any, error) {
		s.mu.Lock()
		e := s.cache[key]
		s.mu.Unlock()
		if !refresh && time.Now().Before(e.expires) {
			return e.data, nil
		}
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		data, err := query(shared)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.cache) >= 128 {
			for k, v := range s.cache {
				if time.Now().After(v.expires) {
					delete(s.cache, k)
				}
			}
			if len(s.cache) >= 128 {
				for k := range s.cache {
					delete(s.cache, k)
					break
				}
			}
		}
		s.cache[key] = overviewEntry{data, time.Now().Add(ttl)}
		return data, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value.(T), nil
}

type Breakdown struct {
	Name     string   `json:"name"`
	Count    int      `json:"count"`
	Share    *float64 `json:"share"`
	Province string   `json:"province,omitempty"`
}

func fraction(n, d int) *float64 {
	if d == 0 {
		return nil
	}
	f := float64(n) / float64(d)
	return &f
}
func distribution(counts map[string]int, total int) []Breakdown {
	out := make([]Breakdown, 0, len(counts))
	for name, n := range counts {
		if n > 0 {
			out = append(out, Breakdown{Name: name, Count: n, Share: fraction(n, total)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Name < out[j].Name
		}
		return out[i].Count > out[j].Count
	})
	return out
}

type OverviewPulse struct {
	AvailablePool int      `json:"available_pool"`
	Binds24H      int      `json:"binds_24h"`
	Unbinds24H    int      `json:"unbinds_24h"`
	Authorized    int      `json:"voip_authorized"`
	PushRate      *float64 `json:"push_delivery_rate_7d"`
	SMSRate       *float64 `json:"sms_acceptance_rate_7d"`
	Cleanup       int      `json:"cleanup_pending"`
	Failed        int      `json:"failed_admin_jobs"`
}
type OverviewHardware struct {
	Boards   []Breakdown `json:"board_models"`
	Chips    []Breakdown `json:"chip_models"`
	Firmware []Breakdown `json:"firmware_versions"`
	OTA      struct {
		Latest   int      `json:"latest"`
		Coverage *float64 `json:"latest_rate"`
		Progress int      `json:"in_progress"`
		Failed   int      `json:"failed"`
	} `json:"ota"`
}
type OverviewSummary struct {
	AsOf       time.Time        `json:"as_of"`
	Users      int              `json:"user_total"`
	Owners     int              `json:"bound_users"`
	Conversion *float64         `json:"conversion_rate"`
	Average    *float64         `json:"devices_per_bound_user"`
	New        int              `json:"new_users"`
	Bound      int              `json:"bound_total"`
	Binds      int              `json:"weekly_binds"`
	Unbinds    int              `json:"weekly_unbinds"`
	Net        int              `json:"weekly_net"`
	UnbindRate *float64         `json:"weekly_unbind_rate"`
	Online     int              `json:"online_devices"`
	Known      bool             `json:"online_known"`
	OnlineRate *float64         `json:"online_rate"`
	Active     int              `json:"active_devices_7d"`
	ActiveRate *float64         `json:"active_rate_7d"`
	Logins     int              `json:"login_users_7d"`
	Pulse      OverviewPulse    `json:"pulse"`
	Hardware   OverviewHardware `json:"hardware"`
}
type OverviewSnapshot struct {
	OverviewSummary
	PushOK, PushTotal, SMSOK, SMSTotal int
	Devices                            []OverviewDevice
}
type OverviewDevice struct {
	ID, Board, Chip, Firmware, Status string
	Latest                            bool
}

func reported(v string) string {
	if strings.TrimSpace(v) == "" {
		return "未上报"
	}
	return strings.TrimSpace(v)
}
func monday(t time.Time) time.Time {
	t = t.In(beijing)
	return time.Date(t.Year(), t.Month(), t.Day()-(int(t.Weekday())+6)%7, 0, 0, 0, 0, beijing)
}
func (s *OverviewService) Summary(ctx context.Context, refresh bool) (OverviewSummary, error) {
	return loadOverview(ctx, s, "summary", 30*time.Second, refresh, func(ctx context.Context) (OverviewSummary, error) {
		now := time.Now().In(beijing)
		raw, err := s.store.Snapshot(ctx, monday(now), now)
		if err != nil {
			return OverviewSummary{}, err
		}
		v := raw.OverviewSummary
		v.AsOf = now
		ids := make([]string, 0, len(raw.Devices))
		boards, chips, firmware := map[string]int{}, map[string]int{}, map[string]int{}
		for _, d := range raw.Devices {
			ids = append(ids, d.ID)
			boards[reported(d.Board)]++
			chips[strings.ToUpper(reported(d.Chip))]++
			firmware[reported(d.Firmware)]++
			switch d.Status {
			case "failed", "rolled_back":
				v.Hardware.OTA.Failed++
			case "downloading", "verifying", "rebooting":
				v.Hardware.OTA.Progress++
			}
			if d.Latest {
				v.Hardware.OTA.Latest++
			}
		}
		v.Bound = len(ids)
		v.Hardware.Boards = distribution(boards, v.Bound)
		v.Hardware.Chips = distribution(chips, v.Bound)
		v.Hardware.Firmware = distribution(firmware, v.Bound)
		v.Hardware.OTA.Coverage = fraction(v.Hardware.OTA.Latest, v.Bound)
		v.Online, v.Known = s.presence.OnlineCount(ctx, ids)
		if v.Known {
			v.OnlineRate = fraction(v.Online, v.Bound)
		}
		v.Conversion = fraction(v.Owners, v.Users)
		v.Average = fraction(v.Bound, v.Owners)
		v.Net = v.Binds - v.Unbinds
		v.UnbindRate = fraction(v.Unbinds, v.Bound+v.Unbinds)
		v.ActiveRate = fraction(v.Active, v.Bound)
		v.Pulse.PushRate = fraction(raw.PushOK, raw.PushTotal)
		v.Pulse.SMSRate = fraction(raw.SMSOK, raw.SMSTotal)
		return v, nil
	})
}

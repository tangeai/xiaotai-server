package admin

import (
	"context"
	"strings"
	"time"

	"thing-connect/internal/tz"
)

type IPCount struct {
	IP             string
	Users, Devices int
}
type GeoPlace struct{ Province, City, Country string }
type GeoStats struct {
	Total     int         `json:"total"`
	Provinces []Breakdown `json:"provinces"`
	Cities    []Breakdown `json:"cities"`
	Overseas  []Breakdown `json:"overseas"`
	Coverage  struct {
		Domestic  int  `json:"domestic"`
		HMT       int  `json:"hmt"`
		Overseas  int  `json:"overseas"`
		Unknown   int  `json:"unknown_ip"`
		Available bool `json:"ipdb_available"`
	} `json:"coverage"`
}
type geoAccumulator struct {
	GeoStats
	provinces, cities, countries map[string]int
}

func newAccumulator() *geoAccumulator {
	return &geoAccumulator{provinces: map[string]int{}, cities: map[string]int{}, countries: map[string]int{}}
}
func regionKind(p GeoPlace) string {
	switch p.Province {
	case "香港特别行政区", "澳门特别行政区", "台湾省":
		return "hmt"
	case "":
		if p.Country != "" {
			return "overseas"
		}
		return "unknown"
	default:
		return "domestic"
	}
}
func (g *geoAccumulator) add(p GeoPlace, n int) {
	if n == 0 {
		return
	}
	g.Total += n
	switch {
	case p.Province != "":
		g.provinces[p.Province] += n
		switch regionKind(p) {
		case "hmt":
			g.Coverage.HMT += n
		default:
			g.Coverage.Domestic += n
		}
		if p.City != "" {
			g.cities[p.Province+"/"+p.City] += n
		}
	case p.Country != "":
		g.countries[p.Country] += n
		g.Coverage.Overseas += n
	default:
		g.Coverage.Unknown += n
	}
}
func (g *geoAccumulator) stats(available bool) GeoStats {
	g.Coverage.Available = available
	g.Provinces = distribution(g.provinces, g.Total)
	g.Cities = distribution(g.cities, g.Total)
	for i, c := range g.Cities {
		g.Cities[i].Province, g.Cities[i].Name, _ = strings.Cut(c.Name, "/")
	}
	g.Overseas = distribution(g.countries, g.Total)
	return g.GeoStats
}
func (s *OverviewService) Geo(ctx context.Context, start, end time.Time, refresh bool) (map[string]GeoStats, error) {
	return loadOverview(ctx, s, overviewKey("geo", start, end), 2*time.Minute, refresh, func(ctx context.Context) (map[string]GeoStats, error) {
		users, devices := newAccumulator(), newAccumulator()
		today := tz.StartOfBeijingDay(time.Now())
		scope, from, to := "new", start.In(tz.Beijing), end.In(tz.Beijing)
		if start.IsZero() {
			scope, from, to = "eod", today, today.AddDate(0, 0, 1)
		}
		if !refresh || today.Before(from) || !today.Before(to) {
			buckets, available, err := s.store.GeoBuckets(ctx, scope, from, to, today)
			if err != nil {
				return nil, err
			}
			if available {
				for b, n := range buckets {
					if b.Subject == "user" {
						users.add(b.GeoPlace, n)
					} else {
						devices.add(b.GeoPlace, n)
					}
				}
				return map[string]GeoStats{"users": users.stats(true), "devices": devices.stats(true)}, nil
			}
		}
		rows, err := s.store.Locations(ctx, start, end)
		if err != nil {
			return map[string]GeoStats{}, err
		}
		available := s.locator.Available()
		for _, row := range rows {
			var p GeoPlace
			if available {
				p = s.locator.Locate(row.IP)
			}
			users.add(p, row.Users)
			devices.add(p, row.Devices)
		}
		return map[string]GeoStats{"users": users.stats(available), "devices": devices.stats(available)}, nil
	})
}

type IPDBStatus struct {
	Available   bool     `json:"available"`
	Source      string   `json:"source"`
	LoadedFiles []string `json:"loaded_files"`
	Partial     bool     `json:"partial"`
}

type GeoStatus struct {
	Available bool   `json:"available"`
	HasMeta   bool   `json:"has_meta"`
	Source    string `json:"source"`
}

type ExternalDataStatus struct {
	IPDB IPDBStatus `json:"ipdb"`
	Geo  GeoStatus  `json:"geo"`
}

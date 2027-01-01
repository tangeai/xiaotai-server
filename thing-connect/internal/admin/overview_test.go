package admin

import (
	"context"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type overviewFixture struct {
	reads     atomic.Int32
	available bool
}

func (f *overviewFixture) Available() bool { return f.available }
func (f *overviewFixture) Locate(ip string) GeoPlace {
	return map[string]GeoPlace{"a": {Province: "广东省", City: "深圳市"}, "b": {Country: "美国"}, "c": {Province: "台湾省"}}[ip]
}
func (f *overviewFixture) OnlineCount(context.Context, []string) (int, bool) { return 0, false }
func (f *overviewFixture) Locations(context.Context, time.Time, time.Time) ([]IPCount, error) {
	f.reads.Add(1)
	return []IPCount{{"a", 2, 1}, {"b", 3, 2}, {"c", 1, 1}, {"", 4, 3}}, nil
}
func (f *overviewFixture) Snapshot(context.Context, time.Time, time.Time) (OverviewSnapshot, error) {
	f.reads.Add(1)
	return OverviewSnapshot{OverviewSummary: OverviewSummary{Unbinds: 1}, Devices: []OverviewDevice{{Board: "A", Status: "failed"}, {Board: "A", Status: "rebooting"}, {}}}, nil
}
func (f *overviewFixture) History(_ context.Context, previous, start, end time.Time, visit func(BindingEvent)) (OverviewHistory, error) {
	f.reads.Add(1)
	visit(BindingEvent{"a", "A", 1, previous})
	visit(BindingEvent{"dirty", "", 2, start})
	visit(BindingEvent{"b", "", 1, start})
	visit(BindingEvent{"b", "", 1, start})
	visit(BindingEvent{"a", "A", 2, end.AddDate(0, 0, -1)})
	return OverviewHistory{Users: map[time.Time]int{previous: 2, start: 3}, Usage: map[time.Time]UsageCounts{start: {1, 2, 3, 4, 5}}}, nil
}

func TestOverviewReports(t *testing.T) {
	f := &overviewFixture{available: true}
	s := NewOverviewService(f, f, f)
	ctx := context.Background()
	start := time.Date(2037, 1, 31, 0, 0, 0, 0, beijing)
	end := start.AddDate(0, 0, 4)
	out, err := s.Weekly(ctx, start, end, false)
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Weeks) != 2 || out.Totals != (UsageCounts{1, 2, 3, 4, 5}) || out.Since != nil {
		t.Fatal(out)
	}
	a, b := out.Weeks[0], out.Weeks[1]
	if !a.Truncated || !b.Truncated || a.End != "2037-02-01" || b.Start != "2037-02-02" || a.Bound != 2 || a.Unbinds != 1 || a.Binds != 2 || *a.Change != 0.5 || b.Bound != 1 || b.Boards[0].Name != "未上报" {
		t.Fatal(out)
	}
	v, err := s.Summary(ctx, false)
	if err != nil {
		t.Fatal(err)
	}

	if v.Known || v.OnlineRate != nil || v.Pulse.PushRate != nil || v.Pulse.SMSRate != nil || *v.UnbindRate != .25 || v.Hardware.Boards[0].Count != 2 || v.Hardware.OTA.Failed != 1 || v.Hardware.OTA.Progress != 1 {
		t.Fatal(v)
	}
	g, err := s.Geo(ctx, start, end, false)
	if err != nil {
		t.Fatal(err)
	}

	u := g["users"]
	if u.Total != 10 || u.Coverage.Domestic != 2 || u.Coverage.HMT != 1 || u.Coverage.Overseas != 3 || u.Coverage.Unknown != 4 || g["devices"].Total != 7 || u.Cities[0].Province != "广东省" {
		t.Fatal(g)
	}
	f.available = false
	g, err = s.Geo(ctx, time.Time{}, time.Time{}, false)
	if err != nil || g["users"].Coverage.Unknown != 10 {
		t.Fatal(g, err)
	}
}

func TestOverviewHTTPAndCache(t *testing.T) {
	f := new(overviewFixture)
	s := NewOverviewService(f, f, f)
	h := &HTTPServer{overview: s}
	r := gin.New()
	for _, kind := range []string{"summary", "weekly", "geo"} {
		r.GET("/"+kind, h.overviewHandler(kind))
	}
	get := func(url string, want int) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if w.Code != want {
			t.Errorf("%s %d %s", url, w.Code, w.Body.String())
		}
	}
	for _, url := range []string{"/geo?scope=range", "/geo?scope=x", "/weekly?start_date=2037-02-29&end_date=2037-03-01", "/weekly?start_date=2037-03-01&end_date=2037-02-01", "/weekly?start_date=2036-01-01&end_date=2037-01-01", "/summary?refresh=x"} {
		get(url, 400)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); get("/weekly", 200) }()
	}
	wg.Wait()
	get("/weekly", 200)
	get("/weekly?refresh=1", 200)
	get("/weekly?start_date=2036-01-01&end_date=2036-12-31", 200)
	get("/geo", 200)
	get("/geo?scope=range&start_date=2036-01-01&end_date=2036-12-31", 200)
	if f.reads.Load() != 5 {
		t.Fatal(f.reads.Load())
	}
}

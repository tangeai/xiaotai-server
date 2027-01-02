package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/servicestatus"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/tz"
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
	return OverviewSnapshot{OverviewSummary: OverviewSummary{Unbinds: 1}, DeviceIDs: []string{"a", "b", "c"},
		Groups: []OverviewHardwareGroup{{Board: "A", Status: "failed", Count: 1}, {Board: "A", Status: "rebooting", Count: 1}, {Count: 1}}}, nil
}
func (f *overviewFixture) GeoBuckets(context.Context, string, time.Time, time.Time, time.Time) (map[GeoBucket]int, bool, error) {
	return nil, false, nil
}
func (f *overviewFixture) Report(_ context.Context, q ReportWindow, visit func(BindingEvent)) (OverviewHistory, error) {
	previous, start, end := q.Previous, q.Start, q.End
	f.reads.Add(1)
	visit(BindingEvent{"a", "A", 1, previous})
	visit(BindingEvent{"dirty", "", 2, start})
	visit(BindingEvent{"b", "", 1, start})
	visit(BindingEvent{"b", "", 1, start})
	visit(BindingEvent{"a", "A", 2, end.AddDate(0, 0, -1)})
	return OverviewHistory{CollectorSince: "2026-01-01", Users: map[time.Time]int{previous: 2, start: 3}, Usage: map[time.Time]UsageCounts{start: {1, 2, 3, 4, 5}}}, nil
}

func TestOverviewReports(t *testing.T) {
	f := &overviewFixture{available: true}
	s := NewOverviewService(f, f, f)
	ctx := context.Background()
	start := time.Date(2037, 1, 31, 0, 0, 0, 0, tz.Beijing)
	end := start.AddDate(0, 0, 4)
	out, err := s.Weekly(ctx, start.UTC(), end.UTC(), false)
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Weeks) != 2 || out.Totals != (UsageCounts{1, 2, 3, 4, 5}) || out.Since != nil {
		t.Fatal(out)
	}
	a, b := out.Weeks[0], out.Weeks[1]
	if a.Start != "2037-01-31" || b.End != "2037-02-03" || !a.Truncated || !b.Truncated || a.End != "2037-02-01" || b.Start != "2037-02-02" || a.Bound != 2 || a.Unbinds != 1 || a.Binds != 2 || *a.Change != 0.5 || b.Bound != 1 || b.Boards[0].Name != "未上报" {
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

type blockedOverview struct {
	overviewFixture
	started chan context.Context
	release chan struct{}
}

func (f *blockedOverview) Snapshot(ctx context.Context, _ time.Time, _ time.Time) (OverviewSnapshot, error) {
	f.reads.Add(1)
	f.started <- ctx
	select {
	case <-ctx.Done():
		return OverviewSnapshot{}, ctx.Err()
	case <-f.release:
		return OverviewSnapshot{}, nil
	}
}
func TestOverviewCallerCancellation(t *testing.T) {
	f := &blockedOverview{started: make(chan context.Context, 2), release: make(chan struct{})}
	s := NewOverviewService(f, f, f)
	caller, cancel := context.WithCancel(context.Background())
	defer cancel()
	results := make(chan error, 2)
	query := func(ctx context.Context) { _, err := s.Summary(ctx, false); results <- err }
	go query(caller)
	shared := <-f.started
	go query(context.Background())
	cancel()
	if deadline, ok := shared.Deadline(); !ok || time.Until(deadline) > 20*time.Second || shared.Err() != nil {
		t.Fatal("shared query depends on first caller")
	}
	close(f.release)
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if f.reads.Load() != 1 || shared.Err() == nil {
		t.Fatal("unexpected query count or context leak")
	}
}

func TestOverviewMissingService(t *testing.T) {
	r := gin.New()
	r.GET("/", new(HTTPServer).overviewHandler("summary"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "未配置") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestOverviewRefreshLimits(t *testing.T) {
	f := new(overviewFixture)
	s := NewOverviewService(f, f, f)
	h := &HTTPServer{overview: s}
	r := gin.New()
	r.GET("/", h.overviewHandler("summary"))
	for i := 0; i <= 16; i++ {
		w := httptest.NewRecorder()
		url := "/?refresh=1"
		if i == 0 {
			url = "/?refresh=0"
		}
		r.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if i == 16 {
			if w.Code != 429 || !strings.Contains(w.Body.String(), `"code":429`) {
				t.Fatal(w.Code, w.Body.String())
			}
		} else if w.Code != 200 || (w.Header().Get("X-Overview-Cache") == "cooldown") != (i >= 2) {
			t.Fatal(i, w.Code, w.Header())
		}
	}
	if f.reads.Load() != 2 {
		t.Fatal(f.reads.Load())
	}
	for i := 0; i < 400; i++ {
		k := strconv.Itoa(i)
		s.localAllow(k, 1)
		s.remember(k, i, time.Now().Add(time.Minute))
	}
	if len(s.cache) != 128 || len(s.limits) != 256 {
		t.Fatal(len(s.cache), len(s.limits))
	}
}

func TestOverviewLiveExternalData(t *testing.T) {
	f := new(overviewFixture)
	s := NewOverviewService(f, f, f)
	h := &HTTPServer{overview: s}
	live := false
	h.SetExternalDataStatus(func() ExternalDataStatus {
		return ExternalDataStatus{Geo: GeoStatus{Available: live, Source: "default"}}
	})
	r := gin.New()
	r.GET("/", h.overviewHandler("geo"))
	for _, live = range []bool{false, true} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/?refresh=1", nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"geo":{"available":`+strconv.FormatBool(live)) {
			t.Fatal(w.Body.String())
		}
	}
	if f.reads.Load() != 1 {
		t.Fatal(f.reads.Load())
	}
}

type failingSnapshot struct{ overviewFixture }

func (f *failingSnapshot) Snapshot(context.Context, time.Time, time.Time) (OverviewSnapshot, error) {
	f.reads.Add(1)
	return OverviewSnapshot{}, errors.New("private SQL detail")
}
func TestOverviewNegativeHTTP(t *testing.T) {
	f := new(failingSnapshot)
	h := &HTTPServer{overview: NewOverviewService(f, f, f)}
	r := gin.New()
	r.GET("/", h.overviewHandler("summary"))
	for _, url := range []string{"/", "/", "/?refresh=1"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if w.Code != 500 || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if f.reads.Load() != 1 {
		t.Fatal(f.reads.Load())
	}
}

func TestServiceStatusOverviewMetrics(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	client := testenv.OpenRedisOrSkip(t, cfg)
	defer client.Close()
	f := new(overviewFixture)
	h := &HTTPServer{store: NewStore(db), statuses: servicestatus.NewAggregator(client), overview: NewOverviewService(f, f, f)}
	r := gin.New()
	r.GET("/", h.serviceStatus)
	for _, q := range []string{"?include_metrics=x", "?include_metrics=", "?include_metrics=1&include_metrics=0", "?include_metrics=0", "", "?include_metrics=1"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/"+q, nil))
		var body struct {
			Code int
			Data map[string]json.RawMessage
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		switch q {
		case "?include_metrics=0":
			if w.Code != 200 || len(body.Data) != 2 || body.Data["services"] == nil || body.Data["recent_audits"] == nil || f.reads.Load() != 0 {
				t.Fatal(w.Body.String())
			}
		case "", "?include_metrics=1":
			var m map[string]int
			if w.Code != 200 || json.Unmarshal(body.Data["metrics"], &m) != nil || len(m) != 7 || m["bound_devices"] != 3 || f.reads.Load() != 1 {
				t.Fatal(w.Body.String())
			}
		default:
			if w.Code != 400 || body.Code != 40000 {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
}

func TestOverviewCanonicalKeys(t *testing.T) {
	start := time.Date(2037, 2, 2, 0, 0, 0, 0, tz.Beijing).UTC()
	end := start.Add(24 * time.Hour)
	if overviewKey("weekly", start, end) != "weekly:2037-02-02:2037-02-03" || overviewKey("geo", start, end) != "geo:range:2037-02-02:2037-02-03" || overviewKey("geo", time.Time{}, time.Time{}) != "geo:all" {
		t.Fatal("noncanonical overview key")
	}
}

func TestOverviewActivityNullHTTP(t *testing.T) {
	f := new(overviewFixture)
	h := &HTTPServer{overview: NewOverviewService(f, f, f)}
	r := gin.New()
	r.GET("/", h.overviewHandler("summary"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	var body struct {
		Data struct{ Activity map[string]*int64 }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 200 || len(body.Data.Activity) != 6 {
		t.Fatal(w.Body.String(), err)
	}
	for _, key := range []string{"dau_devices", "wau_devices", "dau_users", "wau_users", "login_users_1d", "login_users_7d"} {
		if v, ok := body.Data.Activity[key]; !ok || v != nil {
			t.Fatal(w.Body.String())
		}
	}
}

func TestOverviewDeviceUsageBoundary(t *testing.T) {
	since := "2026-06-01"
	day, _ := time.ParseInLocation(time.DateOnly, since, tz.Beijing)
	features := reportFeatures(since)
	if len(features) != 7 {
		t.Fatal(features)
	}
	before := deviceUsage(features, nil, day)
	after := deviceUsage(features, map[string]int{"device_call": 3}, day.AddDate(0, 0, 1))
	for i, f := range features {
		if f.Unit != "台" || f.SubjectType != "device" || i > 0 && features[i-1].SortOrder >= f.SortOrder {
			t.Fatal(f)
		}
		if f.Key == "ai_recognition" {
			if f.Since != nil || *before[f.Key] != 0 {
				t.Fatal(f)
			}
		} else if f.Since == nil || *f.Since != since || before[f.Key] != nil {
			t.Fatal(f)
		}
		want := 0
		if f.Key == "device_call" {
			want = 3
		}
		if after[f.Key] == nil || *after[f.Key] != want {
			t.Fatal(f)
		}
	}
}

func TestOverviewWeekAddDay(t *testing.T) {
	w := OverviewWeek{PushOK: new(int), PushTotal: new(int)}
	n := 4
	wau := int64(7)
	d := ReportDay{BindingDay: BindingDay{Binds: 2, Unbinds: 1, BoundDevices: 4, Boards: map[string]int{"B": 4}}, WeeklyUsers: &wau, PushOK: &n, PushTotal: &n, SMSOK: 2, SMSTotal: 3}
	w.addDay(&d, true, false)
	if w.Bound != 0 || w.WeeklyUsers != nil || *w.PushOK != 4 || *w.PushTotal != 4 {
		t.Fatal(w)
	}
	d.PushOK = nil
	w.addDay(&d, true, true)
	d.PushOK = &n
	w.addDay(&d, false, false)
	if w.Binds != 4 || w.Unbinds != 2 || w.Bound != 4 || w.Boards[0].Name != "B" || *w.WeeklyUsers != 7 || w.PushOK != nil || w.PushTotal != nil || w.SMSOK != 6 || w.SMSTotal != 9 {
		t.Fatal(w)
	}
}

type archivedGeoFixture struct{ overviewFixture }

func (f *archivedGeoFixture) GeoBuckets(_ context.Context, scope string, _, _, _ time.Time) (map[GeoBucket]int, bool, error) {
	return map[GeoBucket]int{{Scope: scope, Subject: "user", GeoPlace: GeoPlace{Country: "美国"}}: 8}, true, nil
}
func TestOverviewGeoRefresh(t *testing.T) {
	f := new(archivedGeoFixture)
	s := NewOverviewService(f, f, f)
	today := tz.StartOfBeijingDay(time.Now())
	var zero time.Time
	for _, tc := range []struct {
		a, b          time.Time
		refresh, live bool
	}{
		{zero, zero, false, false}, {zero, zero, true, true}, {today, today.AddDate(0, 0, 1), false, false}, {today, today.AddDate(0, 0, 1), true, true}, {today.AddDate(0, 0, -1), today, true, false},
	} {
		g, err := s.Geo(context.Background(), tc.a, tc.b, tc.refresh)
		if err != nil || tc.live && g["users"].Total != 10 || !tc.live && g["users"].Coverage.Overseas != 8 {
			t.Fatal(tc, g, err)
		}
	}
	if f.reads.Load() != 2 {
		t.Fatal(f.reads.Load())
	}
}

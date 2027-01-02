package requestguard

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUnreadBodyDrainRemainsBounded(t *testing.T) {
	g, _ := New(Config{Upstream: Limit{Timeout: 80 * time.Millisecond}})
	srv := httptest.NewUnstartedServer(g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) })))
	srv.Config.ReadTimeout = 2 * time.Second
	srv.Start()
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(600 * time.Millisecond))
	_, _ = io.WriteString(c, "POST /v1/user/login HTTP/1.1\r\nHost: example\r\nContent-Length: 100\r\n\r\n")
	// Expired response writes may close the connection instead of returning a
	// response. Either is bounded; waiting for this client's deadline is not.
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if resp != nil {
		_ = resp.Body.Close()
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) && networkErr.Timeout() {
		t.Fatal("unread body outlived request budget")
	}
}

func TestSlowResponseWriteReleasesAdmission(t *testing.T) {
	g, _ := New(Config{Query: Limit{Concurrency: 1, Timeout: 50 * time.Millisecond}})
	done := make(chan time.Duration, 1)
	srv := httptest.NewUnstartedServer(g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/large" {
			start := time.Now()
			_, _ = w.Write(make([]byte, 32<<20))
			done <- time.Since(start)
		} else {
			w.WriteHeader(204)
		}
	})))
	srv.Config.WriteTimeout = 2 * time.Second
	srv.Start()
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "GET /v1/large HTTP/1.1\r\nHost: example\r\n\r\n")
	select {
	case elapsed := <-done:
		if elapsed > 600*time.Millisecond {
			t.Fatalf("write exceeded budget: %v", elapsed)
		}
	case <-time.After(time.Second):
		t.Fatal("slow reader held admission")
	}
	// ServeHTTP's defers run after the handler signals done.
	until := time.Now().Add(time.Second)
	for g.Metrics()["request_query_active"] != 0 && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	w := httptest.NewRecorder()
	g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })).ServeHTTP(w, httptest.NewRequest("GET", "/v1/small", nil))
	if w.Code != 204 {
		t.Fatalf("slot not released: %d", w.Code)
	}
}

func TestKeepAliveGetsFreshDeadlines(t *testing.T) {
	g, _ := New(Config{Upstream: Limit{Timeout: 50 * time.Millisecond}})
	srv := httptest.NewUnstartedServer(g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })))
	srv.Config.IdleTimeout = 2 * time.Second
	srv.Start()
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Second))
	reader := bufio.NewReader(c)
	for i := 0; i < 2; i++ {
		_, _ = io.WriteString(c, "POST /v1/user/login HTTP/1.1\r\nHost: example\r\nContent-Length: 4\r\n\r\nbody")
		resp, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 204 {
			t.Fatal(resp.Status)
		}
		if i == 0 {
			time.Sleep(100 * time.Millisecond)
		}
	}
}

func TestIndependentAdmissionAndCancellation(t *testing.T) {
	g, err := New(Config{Upload: Limit{Concurrency: 1, Timeout: time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	h := g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Classify(r) == "upload" {
			close(entered)
			<-r.Context().Done()
			return
		}
		w.WriteHeader(204)
	}))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/recognition/requests", nil).WithContext(ctx))
	}()
	<-entered
	for _, tc := range []struct {
		method, path string
		status       int
	}{{"POST", "/v1/recognition/requests", 500}, {"GET", "/v1/recognition/config", 204}, {"POST", "/v1/device/token", 204}, {"GET", "/health/ready", 204}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status {
			t.Fatalf("%s status=%d", tc.path, w.Code)
		}
	}
	cancel()
	<-done
	metrics := g.Metrics()
	if metrics["request_upload_active"] != 0 || metrics["request_upload_rejected_total"] != 1 {
		t.Fatal(metrics)
	}
}

func TestDeadlinePropagatesAndReleasesSlot(t *testing.T) {
	g, _ := New(Config{Query: Limit{Concurrency: 1, Timeout: 20 * time.Millisecond}})
	h := g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	for i := 0; i < 2; i++ {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/user/me", nil))
	}
	v := g.Metrics()
	if v["request_query_deadline_exceeded_total"] != 2 || v["request_query_active"] != 0 {
		t.Fatal(v)
	}
}

func TestResourceSuffixCannotBypassAdmission(t *testing.T) {
	if got := Classify(httptest.NewRequest("GET", "/v1/ai/roles/example.js", nil)); got != "upstream" {
		t.Fatalf("resource classified as %q", got)
	}
}

func TestErrorEnvelopeCompatibility(t *testing.T) {
	for _, tc := range []struct {
		path, field string
		status      int
	}{{"/v1/device/token", `"code":50000`, 500}, {"/v1/call/request", `"code":50000`, 200}, {"/v1/voip/device/call", `"code":50000`, 200}, {"/v1/voip/notification/app", `"errcode":10`, 200}} {
		w := httptest.NewRecorder()
		reject(w, httptest.NewRequest("POST", tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.field) || w.Header().Get("Retry-After") == "" {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
}

func TestSlowBodyReadIsInterrupted(t *testing.T) {
	g, _ := New(Config{Upload: Limit{Concurrency: 1, Timeout: 50 * time.Millisecond}})
	done := make(chan error, 1)
	srv := httptest.NewServer(g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.Copy(io.Discard, r.Body)
		done <- err
		w.WriteHeader(400)
	})))
	defer srv.Close()
	c, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = io.WriteString(c, "POST /v1/recognition/requests HTTP/1.1\r\nHost: example\r\nContent-Length: 1000\r\n\r\nx")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("truncated body succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("slow body escaped total budget")
	}
}

func TestInvalidLimitsFailBeforeServing(t *testing.T) {
	for _, c := range []Config{{Query: Limit{Concurrency: -1}}, {Token: Limit{Timeout: -time.Second}}, {Upload: Limit{Timeout: 4 * time.Minute}}} {
		if _, err := New(c); err == nil {
			t.Fatal("accepted invalid limits")
		}
	}
}

func TestClassifyUserDeviceCredentials(t *testing.T) {
	tests := []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/v1/user/device/rtc-token?device_id=100001", "token"},
		{http.MethodPost, "/v1/user/device/watch", "token"},
		{http.MethodGet, "/v1/user/device/watch", "query"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			if got := Classify(httptest.NewRequest(tt.method, tt.path, nil)); got != tt.want {
				t.Errorf("Classify = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestClassifyServiceRoutes(t *testing.T) {
	for class, routes := range map[string][]string{
		"":       {"GET /health/ready", "GET /v1/ai/agent", "GET /v1/board-images/1", "GET /v1/call/group/page"},
		"upload": {"POST /v1/ai/knowledge/files", "POST /v1/recognition/requests", "POST /v1/admin/boards/images", "POST /v1/admin/ota/files", "POST /v1/admin/device-pool/imports"},
		"token":  {"POST /v1/device/token", "GET /v1/ai/token", "GET /v1/user/device/rtc-token", "POST /v1/user/device/watch", "POST /v1/call/group/device/connect-token"},
		"query":  {"GET /v1/recognition/requests", "HEAD /v1/user/device/list", "GET /v1/call/room", "GET /v1/admin/boards/images", "GET /v1/voip/user/contacts"},
		"upstream": {
			"GET /v1/ai/roles", "POST /v1/ai/roles", "DELETE /v1/ai/knowledge/files/1", "GET /v1/ai/knowledge/files",
			"POST /v1/voip/notification/app", "POST /v1/voip/call/start", "POST /v1/voip/device/call",
			"POST /v1/voip/user/sn-ticket", "POST /v1/voip/user/wechat-mini-login",
			"POST /v1/user/send-code", "POST /v1/user/reset-password", "POST /v1/user/login", "POST /v1/user/password-reset/send-code",
			"POST /v1/user/phone/login", "POST /v1/user/phone/send-code", "POST /v1/user/phone/password-reset/send-code",
			"POST /v1/push/internal/events", "POST /v1/push/user/subscriptions", "POST /v1/push/user/device-subscriptions",
		},
		"write": {
			"POST /v1/device/profile", "POST /v1/device/ota/check", "POST /v1/device/ota/status", "POST /v1/device/report", "POST /v1/internal/ota/notify-check",
			"POST /v1/call/group/device/presence", "POST /v1/call/group/device/join", "POST /v1/call/request",
			"POST /v1/call/device/info", "POST /v1/call/device/connection/claim", "POST /v1/call/reject", "POST /v1/call/hangup", "POST /v1/call/cancel",
			"POST /v1/user/device/shares/claim", "DELETE /v1/user/device/shares/grants/1", "POST /v1/internal/devices/force-unbind",
			"PUT /v1/user/device/name", "POST /v1/user/register", "POST /v1/user/password-reset", "DELETE /v1/user/device/reset",
			"POST /v1/recognition/device/negotiate", "PUT /v1/recognition/devices/id/config", "POST /v1/voip/device/call-ended",
			"POST /v1/voip/user/report-auth", "POST /v1/push/user/subscriptions/id/result", "PUT /v1/push/user/preferences/id/kind",
		},
	} {
		for _, route := range routes {
			method, path, _ := strings.Cut(route, " ")
			if got := Classify(httptest.NewRequest(method, path, nil)); got != class {
				t.Errorf("%s: got %q, want %q", route, got, class)
			}
		}
	}
}

func TestLocalWritesWhileUpstreamFull(t *testing.T) {
	g, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	const upstream = 32
	const writes = 128
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	entered := make(chan struct{}, upstream+writes)
	release := make(chan struct{})
	h := g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		if r.URL.Path == "/v1/ai/roles" {
			<-r.Context().Done()
			return
		}
		select {
		case <-release:
			w.WriteHeader(200)
		case <-r.Context().Done():
			w.WriteHeader(504)
		}
	}))
	post := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", path, nil).WithContext(ctx))
		return w
	}
	fill := func(n int, paths ...string) <-chan int {
		t.Helper()
		done := make(chan int, n)
		for i := 0; i < n; i++ {
			path := paths[i%len(paths)]
			go func() { done <- post(path).Code }()
		}
		for i := 0; i < n; i++ {
			select {
			case <-entered:
			case code := <-done:
				t.Fatalf("request finished before release: %d", code)
			case <-ctx.Done():
				t.Fatal("admission blocked")
			}
		}
		return done
	}
	slow := fill(upstream, "/v1/ai/roles")
	fast := fill(writes, "/v1/device/profile", "/v1/device/ota/check")
	if m := g.Metrics(); m["request_upstream_active"] != upstream || m["request_write_active"] != writes || m["request_write_rejected_total"] != 0 {
		t.Fatal(m)
	}
	if w := post("/v1/device/profile"); w.Code != 500 || !strings.Contains(w.Body.String(), `"code":50000`) || w.Header().Get("Retry-After") != "1" {
		t.Fatal(w)
	}
	close(release)
	for i := 0; i < writes; i++ {
		if code := <-fast; code != 200 {
			t.Fatalf("write status %d", code)
		}
	}
	metrics := g.Metrics()
	for key, want := range map[string]int64{"active": 0, "limit": writes, "completed_total": writes, "deadline_exceeded_total": 0, "rejected_total": 1} {
		if got, ok := metrics["request_write_"+key]; !ok || got != want {
			t.Errorf("write %s=%d, want %d", key, got, want)
		}
	}
	if _, ok := metrics["request_write_duration_ms_total"]; !ok || metrics["request_upstream_active"] != upstream {
		t.Fatal(metrics)
	}
	cancel()
	for i := 0; i < upstream; i++ {
		<-slow
	}
}

func TestWriteDeadlineAndLongUpload(t *testing.T) {
	if _, err := New(Config{Write: Limit{Concurrency: -1}}); err == nil {
		t.Fatal("accepted invalid write limit")
	}
	g, err := New(Config{Write: Limit{Timeout: 10 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	g.EnableLongUpload(300 * time.Second)
	if g.lanes["upload"].limit.Timeout != 300*time.Second || g.MaxTimeout() != 300*time.Second {
		t.Fatal("recognition upload budget lost")
	}
	h := g.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/device/report", nil))
	if m := g.Metrics(); m["request_write_deadline_exceeded_total"] != 1 || m["request_write_duration_ms_total"] <= 0 || m["request_write_active"] != 0 {
		t.Fatal(m)
	}
}

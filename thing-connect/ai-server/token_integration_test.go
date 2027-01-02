package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"thing-connect/ai-server/handler"
	"thing-connect/internal/ai"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/cache"
	"thing-connect/internal/testenv"
)

type tokenBinding struct {
	bound bool
	role  string
}

func (d *tokenBinding) IsDeviceBound(context.Context, string) (bool, error)   { return d.bound, nil }
func (d *tokenBinding) GetDeviceRole(context.Context, string) (string, error) { return d.role, nil }

// Done is evaluated when Issue starts waiting on its singleflight result.
type tokenWaiter struct {
	context.Context
	once    sync.Once
	waiting chan<- struct{}
}

func (w *tokenWaiter) Done() <-chan struct{} {
	w.once.Do(func() { w.waiting <- struct{}{} })
	return w.Context.Done()
}

func TestAITokenRejectsUninitializedCounter(t *testing.T) {
	device := &tokenBinding{bound: true}
	missing := cache.NewAITokenCounter(nil)
	if missing != nil {
		t.Fatal("created a counter without Redis")
	}
	for _, counter := range []*cache.AITokenCounter{missing, {}} {
		// Both a typed nil and a zero-value adapter must fail before serving.
		if _, err := ai.NewTokens(device, device, counter, "default", tokenFetcher("", "", "", ""), nil); err == nil {
			t.Fatal("accepted an uninitialized counter")
		}
		if _, _, err := counter.CountTokenAttempt(context.Background(), "device"); err == nil {
			t.Fatal("uninitialized counter returned success")
		}
	}
}

func TestAITokenRedisIntegration(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	device := fmt.Sprintf("aitoken%d", time.Now().UnixNano())
	key := "rl:ai:token:" + device
	defer func() { rdb.Del(context.Background(), key) }()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"device_id": device, "exp": time.Now().Add(time.Minute).Unix()}).SignedString([]byte(cfg.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}

	var upstream, usage atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/token/aichat" || r.Method != http.MethodPost {
			t.Errorf("unexpected upstream %s %s", r.Method, r.URL.Path)
		}
		if upstream.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				t.Error("shared upstream cancelled")
				return
			case <-ctx.Done():
				return
			}
		}
		fmt.Fprint(w, `{"code":0,"data":{"peer_id":"peer","token":"issued"}}`)
	}))
	defer cloud.Close()
	deviceState := &tokenBinding{bound: true, role: "r1"}
	tokens, err := ai.NewTokens(deviceState, deviceState, cache.NewAITokenCounter(rdb), "default", tokenFetcher(cloud.URL, "access", "app", "secret"), func(string) { usage.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	handler.NewServer(cfg.JWTSecret, tokens).Register(router)
	request := func(c context.Context) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/ai/token", nil).WithContext(c)
		req.Header.Set("Authorization", "Bearer "+signed)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status, code int) {
		t.Helper()
		var resp apiresp.JSON
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || w.Code != status || resp.Code != code {
			t.Fatalf("HTTP %d code %d, err=%v", w.Code, resp.Code, err)
		}
		if code == 200 && resp.Data == nil {
			t.Fatal("missing credential")
		}
		if code == 429 && (resp.Msg != "请求过于频繁，请稍后重试" || resp.Data != nil) {
			t.Fatal("incorrect rate limit body")
		}
	}
	counts := func(wantCount, wantCalls int) {
		t.Helper()
		n, err := rdb.Get(ctx, key).Int()
		if err != nil || n != wantCount || int(upstream.Load()) != wantCalls || int(usage.Load()) != wantCalls {
			t.Fatalf("count=%d upstream=%d usage=%d err=%v", n, upstream.Load(), usage.Load(), err)
		}
	}

	first, leave := context.WithCancel(ctx)
	defer leave()
	firstDone := make(chan struct{})
	go func() { defer close(firstDone); request(first) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	const n = 16
	waiting := make(chan struct{}, n)
	results := make(chan *httptest.ResponseRecorder, n)
	for i := 0; i < n; i++ {
		go func() { results <- request(&tokenWaiter{Context: ctx, waiting: waiting}) }()
	}
	for i := 0; i < n; i++ {
		select {
		case <-waiting:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	leave()
	select {
	case <-firstDone:
	case <-time.After(time.Second):
		t.Fatal("cancelled waiter blocked")
	}
	close(release)
	for i := 0; i < n; i++ {
		select {
		case w := <-results:
			check(w, 200, 200)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	counts(1, 1)
	if ttl := rdb.TTL(ctx, key).Val(); ttl < 50*time.Second || ttl > time.Minute {
		t.Fatalf("initial TTL %v", ttl)
	}
	check(request(ctx), 200, 200)
	deviceState.bound = false
	check(request(ctx), 410, 6006)
	counts(1, 1)
	deviceState.bound = true

	// Shorten the window to detect any accidental renewal on later increments.
	if err := rdb.Expire(ctx, key, 23*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	for i := 2; i <= 6; i++ {
		deviceState.role = fmt.Sprint("r", i)
		check(request(ctx), 200, 200)
		counts(i, i)
	}
	deviceState.role = "r7"
	w := request(ctx)
	check(w, 429, 429)
	counts(7, 6)
	retry, err := strconv.Atoi(w.Header().Get("Retry-After"))
	ttl := int(rdb.TTL(ctx, key).Val() / time.Second)
	if err != nil || retry < 1 || retry > 23 || retry < ttl || retry > ttl+1 {
		t.Fatalf("Retry-After=%d TTL=%d", retry, ttl)
	}
	deviceState.role = "r1"
	check(request(ctx), 200, 200)
	counts(7, 6)

	// An over-limit counter without expiry must not permanently lock out a device.
	if removed, err := rdb.Persist(ctx, key).Result(); err != nil || !removed {
		t.Fatalf("remove expiry: %v, %v", removed, err)
	}
	deviceState.role = "r7"
	w = request(ctx)
	check(w, 429, 429)
	counts(8, 6)
	if ttl := rdb.TTL(ctx, key).Val(); ttl < 59*time.Second || ttl > time.Minute || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("repaired TTL=%v Retry-After=%q", ttl, w.Header().Get("Retry-After"))
	}

	// Force a real Redis INCR error without disrupting other tests.
	if err := rdb.Set(ctx, key, "invalid", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	check(request(ctx), 200, 200)
	if upstream.Load() != 7 || usage.Load() != 7 {
		t.Fatal("Redis error did not fail open")
	}
}

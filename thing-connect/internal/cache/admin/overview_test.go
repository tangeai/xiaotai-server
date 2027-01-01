package admincache

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/admin"
	"thing-connect/internal/testenv"
)

type snapshots struct {
	admin.OverviewStore
	admin.OverviewLocator
	reads atomic.Int32
	fail  bool
}

func (s *snapshots) OnlineCount(context.Context, []string) (int, bool) { return 0, true }
func (s *snapshots) Snapshot(context.Context, time.Time, time.Time) (admin.OverviewSnapshot, error) {
	n := s.reads.Add(1)
	if s.fail {
		return admin.OverviewSnapshot{}, errors.New("store failure")
	}
	return admin.OverviewSnapshot{OverviewSummary: admin.OverviewSummary{Users: int(n)}}, nil
}

func TestOverviewSharedCache(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	defer client.Close()
	ctx := context.Background()
	clean := func() {
		client.Del(ctx, overviewPrefix+"summary", overviewPrefix+"refresh-cd:summary", overviewPrefix+"refresh-user:178", overviewPrefix+"refresh-user:179")
	}
	clean()
	defer clean()
	cache := NewOverview(client)
	f := new(snapshots)
	service := func() *admin.OverviewService {
		s := admin.NewOverviewService(f, f, f)
		s.SetCache(cache)
		return s
	}
	a, b := service(), service()
	check := func(s *admin.OverviewService, force bool, want int) {
		t.Helper()
		v, err := s.Summary(ctx, force)
		if err != nil || v.Users != want {
			t.Fatal(v.Users, err)
		}
	}
	check(a, false, 1)
	check(b, false, 1)
	check(b, true, 2)
	check(a, false, 2)
	f.fail = true
	if _, err := a.Summary(ctx, true); err == nil {
		t.Fatal("expected failure")
	}
	check(b, false, 2)
	var wg sync.WaitGroup
	var admitted, limited atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch service().AdmitRefresh(ctx, 178, "summary", time.Time{}, time.Time{}) {
			case admin.RefreshAllowed:
				admitted.Add(1)
			case admin.RefreshLimited:
				limited.Add(1)
			}
		}()
	}
	wg.Wait()
	if admitted.Load() != 1 || limited.Load() != 5 || b.AdmitRefresh(ctx, 179, "summary", time.Time{}, time.Time{}) != admin.RefreshCooldown {
		t.Fatal(admitted.Load(), limited.Load())
	}
	clean()
	if _, err := service().Summary(ctx, false); err == nil {
		t.Fatal("missing failure")
	}
	if _, err := service().Summary(ctx, false); !errors.Is(err, admin.ErrOverviewTemporarilyUnavailable) {
		t.Fatal(err)
	}
	e, ttl, err := cache.Get(ctx, "summary")
	if err != nil || e == nil || e.OK || ttl <= 0 || ttl > 5*time.Second {
		t.Fatal(e, ttl, err)
	}
	clean()
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); cache.SetNegative(ctx, "summary", 5*time.Second) }()
		go func() { defer wg.Done(); cache.Set(ctx, "summary", []byte(`{"user_total":8}`), 30*time.Second) }()
	}
	wg.Wait()
	check(service(), false, 8)
}

func TestOverviewCacheTimeoutFallback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client := redis.NewClient(&redis.Options{Addr: ln.Addr().String(), MaxRetries: -1, ContextTimeoutEnabled: true})
	cache := NewOverview(client)
	ctx := context.Background()
	start := time.Now()
	_, _, err = cache.Get(ctx, "summary")
	if elapsed := time.Since(start); err == nil || elapsed < 400*time.Millisecond || elapsed > time.Second {
		t.Fatal(elapsed, err)
	}
	client.Close()
	f := new(snapshots)
	s := admin.NewOverviewService(f, f, f)
	s.SetCache(cache)
	for i := 0; i < 2; i++ {
		if v, err := s.Summary(ctx, false); err != nil || v.Users != 1 {
			t.Fatal(v, err)
		}
		decision := s.AdmitRefresh(ctx, 1, "summary", time.Time{}, time.Time{})
		if (decision == admin.RefreshAllowed) != (i == 0) {
			t.Fatal(decision)
		}
	}
}

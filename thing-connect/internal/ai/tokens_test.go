package ai

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type tokenDevice struct{}

func (tokenDevice) IsDeviceBound(context.Context, string) (bool, error)   { return true, nil }
func (tokenDevice) GetDeviceRole(context.Context, string) (string, error) { return "", nil }

type tokenCounterFunc func(context.Context, string) (int64, int64, error)

func (f tokenCounterFunc) CountTokenAttempt(ctx context.Context, id string) (int64, int64, error) {
	return f(ctx, id)
}

type cancellingTokenRoles struct{ cancel context.CancelFunc }

func (r cancellingTokenRoles) GetDeviceRole(ctx context.Context, _ string) (string, error) {
	r.cancel()
	return "", ctx.Err()
}

func TestTokenCancelledDuringRoleLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	attempt := make(chan struct{}, 1)
	counter := tokenCounterFunc(func(context.Context, string) (int64, int64, error) {
		attempt <- struct{}{}
		return 1, 60, nil
	})
	fetch := func(context.Context, string, string) (string, string, int32, string, error) {
		t.Error("cancelled request fetched a token for the fallback role")
		return "", "", 0, "", context.Canceled
	}
	s, err := NewTokens(tokenDevice{}, cancellingTokenRoles{cancel}, counter, "default", fetch, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Issue(ctx, "dev"); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
	// A detached flight would execute asynchronously after the waiter returned.
	select {
	case <-attempt:
		t.Fatal("cancelled request consumed quota")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestTokenFailuresAndLimit(t *testing.T) {
	var attempts, calls int
	counter := tokenCounterFunc(func(ctx context.Context, id string) (int64, int64, error) {
		attempts++
		return int64(attempts), 0, nil
	})
	fetch := func(context.Context, string, string) (string, string, int32, string, error) {
		calls++
		if calls%2 == 0 {
			return "", "", 10023, "private", nil
		}
		return "", "", 0, "", errors.New("private")
	}
	if _, err := NewTokens(nil, tokenDevice{}, counter, "role", fetch, nil); err == nil {
		t.Fatal("accepted missing binding checker")
	}
	if _, err := NewTokens(tokenDevice{}, tokenDevice{}, nil, "role", fetch, nil); err == nil {
		t.Fatal("accepted missing Redis counter")
	}
	if _, err := NewTokens(tokenDevice{}, tokenDevice{}, tokenCounterFunc(nil), "role", fetch, nil); err == nil {
		t.Fatal("accepted typed nil counter")
	}
	s, err := NewTokens(tokenDevice{}, tokenDevice{}, counter, "role", fetch, func(string) { t.Error("failure counted as issuance") })
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 6; i++ {
		_, err := s.Issue(context.Background(), "device")
		var rejected *TokenRejected
		if i%2 == 0 {
			if !errors.As(err, &rejected) || rejected.Code != 10023 {
				t.Fatalf("attempt %d: %v", i, err)
			}
		} else if !errors.Is(err, ErrTokenFetch) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	_, err = s.Issue(context.Background(), "device")
	var limited *TokenRateLimit
	if !errors.As(err, &limited) || limited.RetryAfter != 1 || calls != 6 || attempts != 7 || s.cache.ItemCount() != 0 {
		t.Fatalf("attempts=%d calls=%d err=%v", attempts, calls, err)
	}
}

func TestTokenCounterTimeoutFailsOpen(t *testing.T) {
	counter := tokenCounterFunc(func(ctx context.Context, id string) (int64, int64, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > time.Second {
			t.Error("missing short Redis deadline")
			return 0, 0, errors.New("timeout")
		}
		<-ctx.Done()
		return 0, 0, ctx.Err()
	})
	s, err := NewTokens(tokenDevice{}, tokenDevice{}, counter, "role", func(ctx context.Context, id, role string) (string, string, int32, string, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 10*time.Second || time.Until(deadline) < 8*time.Second || ctx.Err() != nil {
			t.Error("invalid upstream deadline")
		}
		return "peer", "token", 0, "", nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.Issue(context.Background(), "dev")
	if err != nil || token.Token != "token" {
		t.Fatalf("error=%v", err)
	}
	_, expiry, found := s.cache.GetWithExpiration("0:dev:role")
	if !found || time.Until(expiry) > time.Minute || time.Until(expiry) < 58*time.Second {
		t.Fatalf("incorrect cache expiry: %v", expiry)
	}
}

func TestAITokenOldFetchCannotPopulateNewRuntimeCache(t *testing.T) {
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var attempts atomic.Int32
	counter := tokenCounterFunc(func(context.Context, string) (int64, int64, error) { return int64(attempts.Add(1)), 60, nil })
	s, err := NewTokens(tokenDevice{}, tokenDevice{}, counter, "role", func(ctx context.Context, id, role string) (string, string, int32, string, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return "", "", 0, "", ctx.Err()
		}
		return "peer", "old", 0, "", nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() {
		defer close(done)
		if got, err := s.Issue(ctx, "dev"); err != nil || got.Token != "old" {
			t.Error("old waiter did not receive its result")
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	s.UpdateRuntime("role", func(context.Context, string, string) (string, string, int32, string, error) {
		return "peer", "new", 0, "", nil
	})
	check := func() {
		t.Helper()
		if got, err := s.Issue(ctx, "dev"); err != nil || got.Token != "new" {
			t.Errorf("new runtime joined stale request: %v", err)
		}
	}
	check()
	close(release)
	<-done
	check()
	if s.cache.ItemCount() != 1 || attempts.Load() != 2 {
		t.Fatalf("cache=%d attempts=%d", s.cache.ItemCount(), attempts.Load())
	}
}

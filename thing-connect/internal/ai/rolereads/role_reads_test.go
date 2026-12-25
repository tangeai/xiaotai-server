package rolereads

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"thing-connect/internal/tirtcapi"
)

type roleFunc func(context.Context, string) (*tirtcapi.Role, error)

func (f roleFunc) GetRole(ctx context.Context, id string) (*tirtcapi.Role, error) { return f(ctx, id) }

func TestRoleReads(t *testing.T) {
	var active, peak atomic.Int32
	entered := make(chan struct{}, 24)
	release := make(chan struct{})
	cloud := roleFunc(func(ctx context.Context, id string) (*tirtcapi.Role, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for p := peak.Load(); p < n; p = peak.Load() {
			if peak.CompareAndSwap(p, n) {
				break
			}
		}
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if id == "fail" {
			return nil, errors.New("failed")
		}
		if id == "first" {
			time.Sleep(10 * time.Millisecond)
		}
		return &tirtcapi.Role{Name: id}, nil
	})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := List(context.Background(), cloud, []string{"first", "default", "fail", "last"}, "default")
			if len(got) != 2 || got[0].Name != "first" || got[1].Name != "last" {
				t.Errorf("order %v", got)
			}
		}()
	}
	for i := 0; i < cap(roleSlots); i++ {
		select {
		case <-entered:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("no parallelism")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := Read(ctx, cloud, "detail"); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
	close(release)
	wg.Wait()
	if peak.Load() != int32(cap(roleSlots)) || len(roleSlots) != 0 {
		t.Fatal(peak.Load(), len(roleSlots))
	}
}

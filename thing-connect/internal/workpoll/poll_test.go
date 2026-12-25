package workpoll

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestHistoryStopsAtPartialBatchOrBudget(t *testing.T) {
	for _, full := range []int{0, 2, 12} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		calls := 0
		history(ctx, func(context.Context) (int64, error) {
			calls++
			if calls <= full {
				return 1000, nil
			}
			return 0, nil
		}, 0, time.Minute)
		cancel()
		if calls != min(full+1, 8) {
			t.Fatalf("full=%d calls=%d", full, calls)
		}
	}
}

func TestPoolWakesPeersAcrossEmptyClaim(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var calls atomic.Int32
	empty := make(chan struct{})
	hit := make(chan struct{})
	Run(ctx, 2, time.Minute, nil, func(wake func()) (bool, error) {
		switch calls.Add(1) {
		case 1:
			close(empty)
			<-hit
			return false, nil
		case 2:
			<-empty
			wake()
			close(hit)
			<-ctx.Done()
			return true, nil
		default:
			cancel()
			return false, nil
		}
	})
	if calls.Load() != 3 {
		t.Fatal("worker slept through a concurrent claim")
	}
}

func TestPollFailureWaitsEvenAfterWake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	calls := 0
	Run(ctx, 1, time.Second, nil, func(wake func()) (bool, error) {
		calls++
		wake()
		return false, context.DeadlineExceeded
	})
	if calls != 1 {
		t.Fatalf("retried failed operation %d times", calls)
	}
}

func TestCommitDuringEmptyClaimWakesOnePoller(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ready := make(chan struct{}, 1)
	calls := 0
	Run(ctx, 1, time.Minute, ready, func(func()) (bool, error) {
		calls++
		if calls == 1 {
			ready <- struct{}{}
		} else {
			cancel()
		}
		return false, nil
	})
	if calls != 2 {
		t.Fatalf("missed commit during empty claim: %d polls", calls)
	}
}

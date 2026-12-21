package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/store"
	"thing-connect/internal/testenv"
)

func newVerificationTest(t *testing.T) (*cacheStore, *redis.Client, context.Context) {
	t.Helper()
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	if err := rdb.Del(ctx, deviceVerificationExpiry, legacyVerificationCount, deviceVerificationReviewGate).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = rdb.Del(ctx, deviceVerificationExpiry, legacyVerificationCount, deviceVerificationReviewGate).Err()
	})
	return NewCacheStore(rdb), rdb, ctx
}

func verificationTestRecord(t *testing.T, n, limit int) store.DeviceVerification {
	t.Helper()
	code := fmt.Sprintf("%06d", n)
	id := fmt.Sprintf("verification-test-%d-%d", time.Now().UnixNano(), n)
	v := store.DeviceVerification{
		DeviceCodeGeneration: store.DeviceCodeGeneration{Code: code, TempClientID: id, TempToken: id},
		Fingerprint:          id, TTL: time.Minute, Limit: limit, Replay: []byte("{}"),
	}
	v.Record, _ = json.Marshal(map[string]string{"code": v.Code, "temp_token": v.TempToken, "temp_client_id": v.TempClientID})
	return v
}

func cleanVerificationTest(t *testing.T, s *cacheStore, v store.DeviceVerification) {
	t.Helper()
	t.Cleanup(func() { _ = s.DelVerifyAndCode(context.Background(), v.Fingerprint, v.DeviceCodeGeneration) })
}

func TestDeviceVerificationConcurrentLimit(t *testing.T) {
	s, rdb, ctx := newVerificationTest(t)
	const limit = 4
	var wg sync.WaitGroup
	var created atomic.Int64
	for i := 0; i < 20; i++ {
		v := verificationTestRecord(t, 810000+i, limit)
		cleanVerificationTest(t, s, v)
		wg.Add(1)
		go func(v store.DeviceVerification) {
			defer wg.Done()
			switch err := s.CreateDeviceVerification(ctx, v); {
			case err == nil:
				created.Add(1)
			case !errors.Is(err, store.ErrDeviceVerificationFull):
				t.Errorf("unexpected create error: %v", err)
			}
		}(v)
	}
	wg.Wait()
	if n := created.Load(); n != limit || rdb.ZCard(ctx, deviceVerificationExpiry).Val() != limit {
		t.Fatalf("created %d, wanted %d", n, limit)
	}
	v := verificationTestRecord(t, 810100, limit)
	v.DeviceID = v.Fingerprint
	cleanVerificationTest(t, s, v)
	if err := s.CreateDeviceVerification(ctx, v); err != nil {
		t.Fatalf("signed report at cap: %v", err)
	}
	if n := rdb.ZCard(ctx, deviceVerificationExpiry).Val(); n != limit+1 {
		t.Fatalf("signed verification was not included: %d", n)
	}
	if pending := rdb.Get(ctx, "pending_bind:"+v.DeviceID).Val(); pending != v.TempClientID {
		t.Fatal("missing signed-report proof")
	}
	if err := s.DelVerifyAndCode(ctx, v.Fingerprint, v.DeviceCodeGeneration); err != nil {
		t.Fatal(err)
	}
	if n := rdb.Exists(ctx, "pending_bind:"+v.DeviceID, "report_fp:"+v.DeviceID).Val(); n != 0 {
		t.Fatal("consumed signed report retained its proof")
	}
}

func TestDeviceVerificationFullRepairsAcrossBatches(t *testing.T) {
	s, rdb, ctx := newVerificationTest(t)
	const limit = verificationBatchSize + 3
	expiry := float64(time.Now().Add(time.Minute).UnixMilli())
	for i := 0; i < limit+1; i++ {
		// Model old User consuming newly indexed reports, including entries
		// with equal scores beyond both the candidate and removal batch sizes.
		if err := rdb.ZAdd(ctx, deviceVerificationExpiry, redis.Z{Member: fmt.Sprintf("old-user-consumed-%03d", i), Score: expiry}).Err(); err != nil {
			t.Fatal(err)
		}
	}
	v := verificationTestRecord(t, 810200, limit)
	cleanVerificationTest(t, s, v)
	if err := s.CreateDeviceVerification(ctx, v); !errors.Is(err, store.ErrDeviceVerificationFull) {
		t.Fatalf("want full before reviewing, got %v", err)
	}
	if err := s.RetryDeviceVerificationAfterReview(ctx, v); err != nil {
		t.Fatal(err)
	}
	if n := rdb.ZCard(ctx, deviceVerificationExpiry).Val(); n != 1 {
		t.Fatalf("retained %d members after reviewing across batches", n)
	}
	if n := rdb.Get(ctx, legacyVerificationCount).Val(); n != "1" {
		t.Fatalf("full review decremented records that old User already consumed: %q", n)
	}
	if err := rdb.Del(ctx, "verify:"+v.Fingerprint, "device_code_lookup:"+v.Code).Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Decr(ctx, legacyVerificationCount).Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.ZAdd(ctx, deviceVerificationExpiry, redis.Z{Member: v.Fingerprint, Score: 1}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneDeviceVerificationExpiry(ctx); err != nil {
		t.Fatal(err)
	}
	if n := rdb.Get(ctx, legacyVerificationCount).Val(); n != "0" {
		t.Fatalf("expiry cleanup decremented an already consumed code: %q", n)
	}
}

func TestDeviceVerificationLegacyAndExpiry(t *testing.T) {
	s, rdb, ctx := newVerificationTest(t)
	old := verificationTestRecord(t, 810300, 1)
	if err := rdb.MSet(ctx, "verify:"+old.Fingerprint, old.Record, "device_code_lookup:"+old.Code, old.Fingerprint, legacyVerificationCount, 1).Err(); err != nil {
		t.Fatal(err)
	}
	cleanVerificationTest(t, s, old)

	first := verificationTestRecord(t, 810301, 1)
	first.TTL = 200 * time.Millisecond
	cleanVerificationTest(t, s, first)
	if err := s.CreateDeviceVerification(ctx, first); err != nil {
		t.Fatalf("legacy unindexed code improperly counted: %v", err)
	}
	if err := s.DelVerifyAndCode(ctx, old.Fingerprint, old.DeviceCodeGeneration); err != nil {
		t.Fatal(err)
	}
	if n := rdb.Get(ctx, legacyVerificationCount).Val(); n != "1" {
		t.Fatalf("legacy consume did not release exactly one slot: %q", n)
	}

	deadline := time.Now().Add(3 * time.Second)
	for rdb.Exists(ctx, "verify:"+first.Fingerprint).Val() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("verify key did not expire")
		}
		time.Sleep(time.Millisecond)
	}
	second := verificationTestRecord(t, 810302, 1)
	cleanVerificationTest(t, s, second)
	if err := s.CreateDeviceVerification(ctx, second); err != nil {
		t.Fatalf("expired index member blocked admission before pruning: %v", err)
	}
	if err := s.PruneDeviceVerificationExpiry(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneDeviceVerificationExpiry(ctx); err != nil {
		t.Fatal(err)
	}
	if n := rdb.Get(ctx, legacyVerificationCount).Val(); n != "2" {
		t.Fatalf("pruning touched the legacy count: %q", n)
	}
	if count := rdb.ZCard(ctx, deviceVerificationExpiry).Val(); count != 1 {
		t.Fatalf("prune removed live index or retained expired one: %d", count)
	}
	if err := s.DelVerifyAndCode(ctx, second.Fingerprint, second.DeviceCodeGeneration); err != nil {
		t.Fatal(err)
	}
	if err := s.DelVerifyAndCode(ctx, second.Fingerprint, second.DeviceCodeGeneration); err != nil {
		t.Fatal(err)
	}
	if n := rdb.Get(ctx, legacyVerificationCount).Val(); n != "1" {
		t.Fatalf("duplicate consume decremented the legacy count: %q", n)
	}
}

type verificationRedisHook struct {
	process  func(context.Context, redis.Cmder) error
	pipeline func(context.Context, []redis.Cmder) error
}

func (h verificationRedisHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h verificationRedisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if h.process != nil {
			if err := h.process(ctx, cmd); err != nil {
				return err
			}
		}
		return next(ctx, cmd)
	}
}

func (h verificationRedisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		if h.pipeline != nil {
			if err := h.pipeline(ctx, cmds); err != nil {
				return err
			}
		}
		return next(ctx, cmds)
	}
}

func TestDeviceVerificationReviewDeadline(t *testing.T) {
	for _, budget := range []time.Duration{300 * time.Millisecond, 20 * time.Second} {
		budget := budget
		t.Run(budget.String(), func(t *testing.T) {
			s, rdb, ctx := newVerificationTest(t)
			v := verificationTestRecord(t, 810400, 1)
			cleanVerificationTest(t, s, v)
			if err := s.CreateDeviceVerification(ctx, v); err != nil {
				t.Fatal(err)
			}
			parent, cancel := context.WithTimeout(ctx, budget)
			defer cancel()
			start := time.Now()
			var visited bool
			rdb.AddHook(verificationRedisHook{pipeline: func(review context.Context, _ []redis.Cmder) error {
				visited = true
				deadline, ok := review.Deadline()
				parentDeadline, _ := parent.Deadline()
				if !ok || deadline.After(parentDeadline) || deadline.After(start.Add(verificationReviewTimeout+100*time.Millisecond)) {
					t.Errorf("invalid review deadline: %v", deadline)
				}
				<-review.Done()
				return review.Err()
			}})
			candidate := verificationTestRecord(t, 810401, 1)
			if err := s.RetryDeviceVerificationAfterReview(parent, candidate); !errors.Is(err, context.DeadlineExceeded) || !visited {
				t.Fatalf("want review deadline error, visited=%v err=%v", visited, err)
			}
			metrics := s.DeviceVerificationReviewMetrics()
			if metrics["device_verification_reviews_total"] != 1 || metrics["device_verification_review_timeouts_total"] != 1 {
				t.Fatalf("review metrics: %v", metrics)
			}
		})
	}
}

func TestDeviceVerificationReviewBudget(t *testing.T) {
	s, rdb, ctx := newVerificationTest(t)
	const limit = 300
	members := make([]redis.Z, 700)
	expiry := float64(time.Now().Add(time.Minute).UnixMilli())
	for i := range members {
		members[i] = redis.Z{Member: fmt.Sprintf("review-budget-%03d", i), Score: expiry}
	}
	if err := rdb.ZAdd(ctx, deviceVerificationExpiry, members...).Err(); err != nil {
		t.Fatal(err)
	}
	var checked, maxChecks, maxRemovals int
	rdb.AddHook(verificationRedisHook{
		pipeline: func(_ context.Context, cmds []redis.Cmder) error {
			checked += len(cmds)
			maxChecks = max(maxChecks, len(cmds))
			return nil
		},
		process: func(_ context.Context, cmd redis.Cmder) error {
			if cmd.Name() == "evalsha" && cmd.Args()[1] == removeMissingVerifications.Hash() {
				maxRemovals = max(maxRemovals, cmd.Args()[2].(int)-1)
			}
			return nil
		},
	})
	v := verificationTestRecord(t, 810600, limit)
	cleanVerificationTest(t, s, v)
	if err := s.RetryDeviceVerificationAfterReview(ctx, v); err != nil {
		t.Fatal(err)
	}
	if n := rdb.ZCard(ctx, deviceVerificationExpiry).Val(); n != 101 || checked != 2*limit || maxChecks != 128 || maxRemovals != 128 {
		t.Fatalf("remaining=%d checked=%d max check batch=%d max removal batch=%d", n, checked, maxChecks, maxRemovals)
	}
}

func TestDeviceVerificationReviewGateAcrossInstances(t *testing.T) {
	s, rdb, ctx := newVerificationTest(t)
	otherRedis := redis.NewClient(rdb.Options())
	t.Cleanup(func() { _ = otherRedis.Close() })
	other := NewCacheStore(otherRedis)
	const limit = 4
	for i := 0; i < limit; i++ {
		if err := rdb.ZAdd(ctx, deviceVerificationExpiry, redis.Z{
			Member: fmt.Sprintf("review-gate-%03d", i), Score: float64(time.Now().Add(time.Minute).UnixMilli()),
		}).Err(); err != nil {
			t.Fatal(err)
		}
	}
	started, release := make(chan struct{}), make(chan struct{})
	finalCheck, resume := make(chan struct{}), make(chan struct{})
	var allowReview, allowFinalCheck sync.Once
	unblockReview := func() { allowReview.Do(func() { close(release) }) }
	unblockFinal := func() { allowFinalCheck.Do(func() { close(resume) }) }
	defer unblockReview()
	defer unblockFinal()
	rdb.AddHook(verificationRedisHook{
		pipeline: func(ctx context.Context, _ []redis.Cmder) error {
			close(started)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
		process: func(ctx context.Context, cmd redis.Cmder) error {
			if cmd.Name() != "evalsha" || cmd.Args()[1] != createVerification.Hash() {
				return nil
			}
			close(finalCheck)
			select {
			case <-resume:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	candidate := verificationTestRecord(t, 810700, limit)
	cleanVerificationTest(t, other, candidate)
	complete := make(chan error, 1)
	go func() { complete <- s.RetryDeviceVerificationAfterReview(ctx, candidate) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("winning instance did not start a review")
	}
	var wg sync.WaitGroup
	for i := 0; i < 49; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := other.RetryDeviceVerificationAfterReview(ctx, candidate); !errors.Is(err, store.ErrDeviceVerificationFull) {
				t.Errorf("contending instance got %v, want full", err)
			}
		}()
	}
	wg.Wait()
	unblockReview()
	select {
	case <-finalCheck:
	case <-time.After(2 * time.Second):
		t.Fatal("winning instance did not reach final admission after cleanup")
	}

	// Fill the reclaimed capacity before the reviewing request's final check.
	var admitted atomic.Int64
	for i := 0; i < 12; i++ {
		v := verificationTestRecord(t, 810701+i, limit)
		cleanVerificationTest(t, other, v)
		wg.Add(1)
		go func(v store.DeviceVerification) {
			defer wg.Done()
			if err := other.CreateDeviceVerification(ctx, v); err == nil {
				admitted.Add(1)
			} else if !errors.Is(err, store.ErrDeviceVerificationFull) {
				t.Errorf("unexpected admission error: %v", err)
			}
		}(v)
	}
	wg.Wait()
	unblockFinal()
	if err := <-complete; !errors.Is(err, store.ErrDeviceVerificationFull) {
		t.Fatalf("final admission = %v, want full after concurrent issuance", err)
	}
	if s.DeviceVerificationReviewMetrics()["device_verification_reviews_total"] != 1 ||
		other.DeviceVerificationReviewMetrics()["device_verification_reviews_total"] != 0 {
		t.Fatal("expected only the winning instance to perform a review")
	}
	if n := rdb.ZCard(ctx, deviceVerificationExpiry).Val(); n != limit || admitted.Load() != limit {
		t.Fatalf("concurrent admission exceeded or underfilled cap: live=%d admitted=%d", n, admitted.Load())
	}
	if err := other.RetryDeviceVerificationAfterReview(ctx, candidate); !errors.Is(err, store.ErrDeviceVerificationFull) ||
		other.DeviceVerificationReviewMetrics()["device_verification_reviews_total"] != 0 {
		t.Fatalf("retry during cooldown returned %v", err)
	}
	limitTime := time.Now().Add(6 * time.Second)
	for rdb.Exists(ctx, deviceVerificationReviewGate).Val() != 0 {
		if time.Now().After(limitTime) {
			t.Fatal("review gate did not expire automatically")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := other.RetryDeviceVerificationAfterReview(ctx, candidate); !errors.Is(err, store.ErrDeviceVerificationFull) ||
		other.DeviceVerificationReviewMetrics()["device_verification_reviews_total"] != 1 {
		t.Fatalf("retry after cooldown returned %v", err)
	}
}

func TestDeviceVerificationReviewAndLateConsumePreserveReissue(t *testing.T) {
	s, rdb, ctx := newVerificationTest(t)
	old := verificationTestRecord(t, 810500, 1)
	issued := verificationTestRecord(t, 810501, 1)
	issued.Fingerprint = old.Fingerprint
	issued.DeviceID = issued.Fingerprint // Signed replacement can proceed at cap.
	cleanVerificationTest(t, s, old)
	cleanVerificationTest(t, s, issued)
	if err := s.CreateDeviceVerification(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Del(ctx, "verify:"+old.Fingerprint, "device_code_lookup:"+old.Code).Err(); err != nil {
		t.Fatal(err)
	}
	var replaced bool
	rdb.AddHook(verificationRedisHook{process: func(ctx context.Context, cmd redis.Cmder) error {
		if replaced || cmd.Name() != "evalsha" || cmd.Args()[1] != removeMissingVerifications.Hash() {
			return nil
		}
		replaced = true
		return s.CreateDeviceVerification(ctx, issued)
	}})
	candidate := verificationTestRecord(t, 810502, 1)
	if err := s.RetryDeviceVerificationAfterReview(ctx, candidate); !errors.Is(err, store.ErrDeviceVerificationFull) || !replaced {
		t.Fatalf("expected concurrent reissue to keep cap full: replaced=%v err=%v", replaced, err)
	}
	if err := s.DelVerifyAndCode(ctx, old.Fingerprint, old.DeviceCodeGeneration); err != nil {
		t.Fatal(err)
	}
	if n := rdb.Exists(ctx, "verify:"+issued.Fingerprint, "device_code_lookup:"+issued.Code).Val(); n != 2 || rdb.ZCard(ctx, deviceVerificationExpiry).Val() != 1 {
		t.Fatal("late consume or review removed the replacement")
	}
}

func TestDeviceVerificationReviewGatePreservesRedisError(t *testing.T) {
	s, rdb, ctx := newVerificationTest(t)
	failure := errors.New("Redis gate unavailable")
	rdb.AddHook(verificationRedisHook{process: func(_ context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "set" && cmd.Args()[1] == deviceVerificationReviewGate {
			return failure
		}
		return nil
	}})
	v := verificationTestRecord(t, 810800, 1)
	if err := s.RetryDeviceVerificationAfterReview(ctx, v); !errors.Is(err, failure) {
		t.Fatalf("gate error = %v, want dependency failure", err)
	}
	if n := s.DeviceVerificationReviewMetrics()["device_verification_reviews_total"]; n != 0 {
		t.Fatalf("failed acquisition counted as a review: %d", n)
	}
}

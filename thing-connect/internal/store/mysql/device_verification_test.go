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
	if err := rdb.Del(ctx, deviceVerificationExpiry, legacyVerificationCount).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Del(ctx, deviceVerificationExpiry, legacyVerificationCount).Err() })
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
	s, rdb, ctx := newVerificationTest(t)
	v := verificationTestRecord(t, 810400, 1)
	cleanVerificationTest(t, s, v)
	if err := s.CreateDeviceVerification(ctx, v); err != nil {
		t.Fatal(err)
	}
	var visited bool
	rdb.AddHook(verificationRedisHook{pipeline: func(ctx context.Context, _ []redis.Cmder) error {
		visited = true
		<-ctx.Done()
		return ctx.Err()
	}})
	candidate := verificationTestRecord(t, 810401, 1)
	deadline, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if err := s.RetryDeviceVerificationAfterReview(deadline, candidate); !errors.Is(err, context.DeadlineExceeded) || !visited {
		t.Fatalf("want review deadline error, visited=%v err=%v", visited, err)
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

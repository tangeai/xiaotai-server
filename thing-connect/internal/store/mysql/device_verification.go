package mysql

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/store"
)

const (
	deviceVerificationExpiry     = "device:verification:expiry"
	deviceVerificationReviewGate = "device:verification:review_gate"
	legacyVerificationCount      = "global:pending_codes"
	verificationBatchSize        = 128
	verificationReviewTimeout    = 3 * time.Second
	verificationReviewCooldown   = time.Second
)

const verificationTime = `
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
`

var createVerification = redis.NewScript(verificationTime + `
if #KEYS == 5 and redis.call('ZCOUNT', KEYS[1], '(' .. now, '+inf') >= tonumber(ARGV[5]) then
	return 'full'
end
if redis.call('EXISTS', KEYS[2]) == 1 then return 'pending' end
if redis.call('EXISTS', KEYS[3]) == 1 then return 'collision' end
local expires = now + tonumber(ARGV[4])
redis.call('ZADD', KEYS[1], expires, ARGV[1])
redis.call('SET', KEYS[2], ARGV[2], 'PXAT', expires)
redis.call('SET', KEYS[3], ARGV[1], 'PXAT', expires)
redis.call('SET', KEYS[4], ARGV[3], 'PXAT', expires)
if #KEYS == 7 then
	redis.call('SET', KEYS[6], ARGV[6], 'PXAT', expires)
	redis.call('SET', KEYS[7], ARGV[1], 'PXAT', expires)
end
redis.pcall('INCR', KEYS[5])
return 'created'
`)

func (s *cacheStore) CreateDeviceVerification(ctx context.Context, v store.DeviceVerification) error {
	if v.TTL <= 0 {
		return errors.New("invalid device verification TTL")
	}
	keys := []string{
		deviceVerificationExpiry, "verify:" + v.Fingerprint, "device_code_lookup:" + v.Code,
		"rate_reply:" + v.Fingerprint, legacyVerificationCount,
	}
	if v.DeviceID != "" {
		keys = append(keys, "pending_bind:"+v.DeviceID, "report_fp:"+v.DeviceID)
	}
	args := []any{v.Fingerprint, v.Record, v.Replay, max(1, v.TTL.Milliseconds()), v.Limit, v.TempClientID}
	status, err := createVerification.Run(ctx, s.rdb, keys, args...).Text()
	if err != nil {
		return fmt.Errorf("device verification Redis operation: %w", err)
	}
	switch status {
	case "created":
		return nil
	case "full":
		return store.ErrDeviceVerificationFull
	case "pending":
		return store.ErrDeviceVerificationPending
	case "collision":
		return store.ErrDeviceVerificationCollision
	default:
		return fmt.Errorf("unexpected device verification status %q", status)
	}
}

type deviceVerificationReviewMetrics struct {
	started  atomic.Int64
	timeouts atomic.Int64
}

func (s *cacheStore) DeviceVerificationReviewMetrics() map[string]int64 {
	return map[string]int64{
		"device_verification_reviews_total":         s.reviewMetrics.started.Load(),
		"device_verification_review_timeouts_total": s.reviewMetrics.timeouts.Load(),
	}
}

// RetryDeviceVerificationAfterReview is called at most once per Report, only
// after the atomic admission check has returned full.
func (s *cacheStore) RetryDeviceVerificationAfterReview(ctx context.Context, v store.DeviceVerification) error {
	reviewCtx, cancel := context.WithTimeout(ctx, verificationReviewTimeout)
	defer cancel()

	// Keep the gate through the longest review plus cooldown, including when a
	// caller exits early or the process crashes. All Device instances share it.
	allowed, err := s.rdb.SetNX(reviewCtx, deviceVerificationReviewGate, "1", verificationReviewTimeout+verificationReviewCooldown).Result()
	if err != nil {
		return fmt.Errorf("acquire device verification review gate: %w", err)
	}
	if !allowed {
		return store.ErrDeviceVerificationFull
	}
	s.reviewMetrics.started.Add(1)

	err = s.reviewDeviceVerifications(reviewCtx, v.Limit)
	if err == nil {
		err = s.CreateDeviceVerification(reviewCtx, v)
	}
	if err != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(reviewCtx.Err(), context.DeadlineExceeded)) {
		s.reviewMetrics.timeouts.Add(1)
	}
	if err != nil {
		return fmt.Errorf("review device verification capacity: %w", err)
	}
	return nil
}

var removeMissingVerifications = redis.NewScript(`
for i = 2, #KEYS do
	if redis.call('EXISTS', KEYS[i]) == 0 then
		local member = ARGV[i - 1]
		redis.call('ZREM', KEYS[1], member)
	end
end
return 1
`)

// Only the full admission path checks for deletions by older User instances.
// Defer removals until all pages have been read so our own deletes cannot shift
// the offsets, including when many entries share an expiry. Changes by other
// writers may move the window. The final admission and the deletion check each
// execute atomically against the then-current keys.
func (s *cacheStore) reviewDeviceVerifications(ctx context.Context, limit int) error {
	now, err := s.rdb.Time(ctx).Result()
	if err != nil {
		return err
	}
	// Check up to two limit-sized windows, including when trusted signed
	// reports are allowed to exceed the unsigned admission limit.
	budget := min(int64(limit), math.MaxInt64/2) * 2
	var missing []string
	for offset := int64(0); offset < budget; {
		if err := ctx.Err(); err != nil {
			return err
		}
		count := min(verificationBatchSize, budget-offset)
		rows, err := s.rdb.ZRevRangeWithScores(ctx, deviceVerificationExpiry, offset, offset+count-1).Result()
		if err != nil {
			return err
		}
		var members []string
		for _, row := range rows {
			if row.Score <= float64(now.UnixMilli()) {
				break
			}
			members = append(members, row.Member.(string))
		}
		if len(members) == 0 {
			break
		}
		exists := make([]*redis.IntCmd, len(members))
		_, err = s.rdb.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			for i, member := range members {
				exists[i] = pipe.Exists(ctx, "verify:"+member)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for i, reply := range exists {
			if reply.Val() == 0 {
				missing = append(missing, members[i])
			}
		}
		if len(members) < int(count) {
			break
		}
		offset += count
	}

	for len(missing) != 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		count := min(len(missing), verificationBatchSize)
		keys := make([]string, count+1)
		keys[0] = deviceVerificationExpiry
		members := make([]any, count)
		for i, member := range missing[:count] {
			keys[i+1] = "verify:" + member
			members[i] = member
		}
		if err := removeMissingVerifications.Run(ctx, s.rdb, keys, members...).Err(); err != nil {
			return err
		}
		missing = missing[count:]
	}
	return nil
}

var consumeVerification = redis.NewScript(`
local raw = redis.call('GET', KEYS[2])
if not raw then return 0 end
local v = cjson.decode(raw)
if v.code ~= ARGV[2] or v.temp_token ~= ARGV[3] or v.temp_client_id ~= ARGV[4] then return 0 end
local lookup = redis.call('GET', KEYS[3])
local oldLookup = redis.call('GET', KEYS[4])
local clearPending = #KEYS == 9 and redis.call('GET', KEYS[8]) == ARGV[4]
local clearFingerprint = clearPending and redis.call('GET', KEYS[9]) == ARGV[1]
redis.call('ZREM', KEYS[1], ARGV[1])
redis.call('DEL', KEYS[2], KEYS[5], KEYS[6])
if lookup == ARGV[1] then redis.call('DEL', KEYS[3]) end
if oldLookup == ARGV[1] then redis.call('DEL', KEYS[4]) end
if clearPending then redis.call('DEL', KEYS[8]) end
if clearFingerprint then redis.call('DEL', KEYS[9]) end
redis.pcall('DECR', KEYS[7])
return 1
`)

func (s *cacheStore) DelVerifyAndCode(ctx context.Context, physHash string, v store.DeviceCodeGeneration) error {
	keys := []string{
		deviceVerificationExpiry, "verify:" + physHash, "device_code_lookup:" + v.Code,
		"code_lookup:" + v.Code, "rate:" + physHash, "rate_reply:" + physHash, legacyVerificationCount,
	}
	if v.DeviceID != "" {
		keys = append(keys, "pending_bind:"+v.DeviceID, "report_fp:"+v.DeviceID)
	}
	return consumeVerification.Run(ctx, s.rdb, keys, physHash, v.Code, v.TempToken, v.TempClientID).Err()
}

var pruneVerificationExpiry = redis.NewScript(verificationTime + `
local due = redis.call('ZRANGEBYSCORE', KEYS[1], '-inf', now, 'LIMIT', 0, ARGV[1])
if #due > 0 then
	redis.call('ZREM', KEYS[1], unpack(due))
end
return #due
`)

// PruneDeviceVerificationExpiry reclaims expired index members. Admission uses
// the live score range and never depends on how far this cleanup has advanced.
// Expiry alone cannot distinguish natural expiration from an older User that
// already decremented its counter, so this worker never adjusts the legacy count.
func (s *cacheStore) PruneDeviceVerificationExpiry(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		removed, err := pruneVerificationExpiry.Run(ctx, s.rdb,
			[]string{deviceVerificationExpiry}, verificationBatchSize).Int()
		if err != nil || removed < verificationBatchSize {
			return err
		}
	}
}

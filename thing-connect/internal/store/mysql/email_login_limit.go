package mysql

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"thing-connect/internal/service"
)

// Count failures and in-flight attempts together. Admission at both scopes is
// atomic, so parallel guesses cannot bypass the limits and a denied account
// attempt cannot consume the shared IP budget.
var reserveEmailLoginAttempt = redis.NewScript(`
	for i, key in ipairs(KEYS) do
		if redis.call('SISMEMBER', key, ARGV[3]) == 0 and redis.call('SCARD', key) >= tonumber(ARGV[i]) then
			return 0
		end
	end
	for _, key in ipairs(KEYS) do
		if redis.call('SADD', key, ARGV[3]) == 1 and redis.call('SCARD', key) == 1 then
			redis.call('PEXPIRE', key, ARGV[4])
		end
	end
	return 1
`)

var releaseEmailLoginAttempt = redis.NewScript(`
	for _, key in ipairs(KEYS) do
		redis.call('SREM', key, ARGV[1])
	end
	return 1
`)

func (s *cacheStore) ReserveEmailLoginAttempt(ctx context.Context, ip, accountSource string, ipMax, accountSourceMax int, window time.Duration) (func(context.Context) error, error) {
	keys := []string{"login:email:failures:ip:" + ip, "login:email:failures:account-source:" + accountSource}
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	attempt := id.String()
	allowed, err := reserveEmailLoginAttempt.Run(ctx, s.rdb, keys, ipMax, accountSourceMax, attempt, window.Milliseconds()).Int()
	if err != nil {
		return nil, err
	}
	if allowed == 0 {
		return nil, service.ErrRateLimit
	}
	return func(ctx context.Context) error {
		// Removing a specific member is safe after retry or window rollover.
		return releaseEmailLoginAttempt.Run(ctx, s.rdb, keys, attempt).Err()
	}, nil
}

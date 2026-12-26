package testenv

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"thing-connect/internal/config"
)

// OpenSendRedisOrSkip gives each test private admission counters, including
// global windows. The real Lua script owns their TTLs even on client shutdown.
func OpenSendRedisOrSkip(t testing.TB, cfg *config.Config) *redis.Client {
	t.Helper()
	r := OpenRedisOrSkip(t, cfg)
	r.AddHook(sendNamespace("test:" + uuid.NewString() + ":"))
	return r
}

type sendNamespace string

func (sendNamespace) DialHook(next redis.DialHook) redis.DialHook { return next }
func (sendNamespace) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (prefix sendNamespace) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		args := cmd.Args()
		for i, arg := range args {
			key, ok := arg.(string)
			if ok && (strings.HasPrefix(key, "password_reset_attempt:email-code:send:") || strings.HasPrefix(key, "phone_code:limit:send:") || strings.HasPrefix(key, "phone_code:limit:cooldown:")) {
				args[i] = string(prefix) + key
			}
		}
		return next(ctx, cmd)
	}
}

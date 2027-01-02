package cache

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"
)

type AITokenCounter struct{ client *redis.Client }

func NewAITokenCounter(client *redis.Client) *AITokenCounter {
	if client == nil {
		return nil
	}
	return &AITokenCounter{client: client}
}

var countAITokenAttempt = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
local ttl = redis.call('TTL', KEYS[1])
if count == 1 or ttl < 0 then
  redis.call('EXPIRE', KEYS[1], 60)
  ttl = 60
end
return {count, ttl}
`)

func (c *AITokenCounter) Validate() error {
	if c == nil || c.client == nil {
		return errors.New("AI token counter requires a Redis client")
	}
	return nil
}

func (c *AITokenCounter) CountTokenAttempt(ctx context.Context, deviceID string) (int64, int64, error) {
	if err := c.Validate(); err != nil {
		return 0, 0, err
	}
	values, err := countAITokenAttempt.Run(ctx, c.client, []string{"rl:ai:token:" + deviceID}).Int64Slice()
	if err != nil {
		return 0, 0, err
	}
	if len(values) != 2 {
		return 0, 0, errors.New("unexpected AI token counter reply")
	}
	return values[0], values[1], nil
}

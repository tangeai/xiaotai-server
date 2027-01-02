package cache

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"
)

type AITokenCounter struct{ client *redis.Client }

func NewAITokenCounter(client *redis.Client) *AITokenCounter {
	return &AITokenCounter{client: client}
}

const countAITokenAttempt = `
local count = redis.call('INCR', KEYS[1])
if count == 1 then redis.call('EXPIRE', KEYS[1], 60) end
return {count, redis.call('TTL', KEYS[1])}
`

func (c *AITokenCounter) CountTokenAttempt(ctx context.Context, deviceID string) (int64, int64, error) {
	values, err := c.client.Eval(ctx, countAITokenAttempt, []string{"rl:ai:token:" + deviceID}).Int64Slice()
	if err != nil {
		return 0, 0, err
	}
	if len(values) != 2 {
		return 0, 0, errors.New("unexpected AI token counter reply")
	}
	return values[0], values[1], nil
}

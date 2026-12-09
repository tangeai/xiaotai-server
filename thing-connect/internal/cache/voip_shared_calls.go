package cache

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

type VoipSharedCallAttempts struct{ client *redis.Client }

func NewVoipSharedCallAttempts(client *redis.Client) VoipSharedCallAttempts {
	return VoipSharedCallAttempts{client: client}
}

func sharedCallAttemptKey(id string) string { return "voip:shared-attempt:" + id }

func (s VoipSharedCallAttempts) Save(ctx context.Context, id, value string) error {
	return s.client.Set(ctx, sharedCallAttemptKey(id), value, 3*time.Minute).Err()
}

func (s VoipSharedCallAttempts) Matches(ctx context.Context, id, expected string) (bool, error) {
	value, err := s.client.Get(ctx, sharedCallAttemptKey(id)).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	return value == expected, err
}

// Bind a ticket to the first room while permitting callback retries.
var bindSharedCallRoom = redis.NewScript(`
local value = redis.call("GET", KEYS[1])
if value == ARGV[2] then return 1 end
if value ~= ARGV[1] then return 0 end
redis.call("SET", KEYS[1], ARGV[2], "KEEPTTL")
return 1
`)

func (s VoipSharedCallAttempts) BindRoom(ctx context.Context, id, expected, room string) (bool, error) {
	bound, err := bindSharedCallRoom.Run(ctx, s.client, []string{sharedCallAttemptKey(id)}, expected, expected+"\n"+room).Int()
	return bound == 1, err
}

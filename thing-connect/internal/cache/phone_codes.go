package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/service"
)

type phoneCodeStore struct{ client *redis.Client }

func NewPhoneCodeStore(client *redis.Client) service.PhoneCodeStore {
	return &phoneCodeStore{client: client}
}

var allowPhoneCodeRequest = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
    redis.call('PEXPIRE', KEYS[1], ARGV[2])
end
if count <= tonumber(ARGV[1]) then return 1 end
return 0`)

func (s *phoneCodeStore) AllowRequest(ctx context.Context, key string, maxRequests int, window time.Duration) (bool, error) {
	allowed, err := allowPhoneCodeRequest.Run(ctx, s.client, []string{"phone_code:limit:" + key}, maxRequests, window.Milliseconds()).Int()
	return allowed == 1, err
}

// Preserve the rate limit keys and windows used by earlier deployments.
var allowPhoneCodeSend = redis.NewScript(`
if tonumber(redis.call('GET', KEYS[1]) or '0') >= tonumber(ARGV[1]) or
   tonumber(redis.call('GET', KEYS[2]) or '0') >= tonumber(ARGV[2]) or
   redis.call('EXISTS', KEYS[3]) == 1 then
    return 0
end
for i = 1, 2 do
    if redis.call('INCR', KEYS[i]) == 1 then
        redis.call('PEXPIRE', KEYS[i], ARGV[3])
    end
end
redis.call('SET', KEYS[3], 1, 'PX', ARGV[4])
return 1`)

func (s *phoneCodeStore) AllowSend(ctx context.Context, phoneKey, ipKey string, numberLimit, ipLimit int, window, cooldown time.Duration) (bool, error) {
	keys := []string{
		"phone_code:limit:send:phone:" + phoneKey,
		"phone_code:limit:send:ip:" + ipKey,
		"phone_code:limit:cooldown:phone:" + phoneKey,
	}
	allowed, err := allowPhoneCodeSend.Run(ctx, s.client, keys, numberLimit, ipLimit, window.Milliseconds(), cooldown.Milliseconds()).Int()
	return allowed == 1, err
}

func (s *phoneCodeStore) ReserveDelivery(ctx context.Context, key, delivery string, ttl time.Duration) (bool, error) {
	return s.client.SetNX(ctx, phoneDeliveryKey(key), delivery, ttl).Result()
}

var publishPhoneCode = redis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
redis.call('HSET', KEYS[2], 'digest', ARGV[2], 'remaining', ARGV[3])
redis.call('PEXPIRE', KEYS[2], ARGV[4])
redis.call('DEL', KEYS[1])
return 1`)

func (s *phoneCodeStore) PublishDelivery(ctx context.Context, key, delivery, digest string, attempts int, ttl time.Duration) (bool, error) {
	keys := []string{phoneDeliveryKey(key), phoneChallengeKey(key)}
	published, err := publishPhoneCode.Run(ctx, s.client, keys, delivery, digest, attempts, ttl.Milliseconds()).Int()
	return published == 1, err
}

var releasePhoneCodeDelivery = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
    return redis.call('DEL', KEYS[1])
end
return 0`)

func (s *phoneCodeStore) ReleaseDelivery(ctx context.Context, key, delivery string) error {
	return releasePhoneCodeDelivery.Run(ctx, s.client, []string{phoneDeliveryKey(key)}, delivery).Err()
}

var consumePhoneCode = redis.NewScript(`
local digest = redis.call('HGET', KEYS[1], 'digest')
if not digest then return 0 end
if digest == ARGV[1] then
    return redis.call('DEL', KEYS[1])
end
if redis.call('HINCRBY', KEYS[1], 'remaining', -1) <= 0 then
    redis.call('DEL', KEYS[1])
end
return 0`)

func (s *phoneCodeStore) ConsumeCode(ctx context.Context, key, digest string) (bool, error) {
	consumed, err := consumePhoneCode.Run(ctx, s.client, []string{phoneChallengeKey(key)}, digest).Int()
	return consumed == 1, err
}

func phoneDeliveryKey(key string) string  { return "phone_code:{" + key + "}:delivery" }
func phoneChallengeKey(key string) string { return "phone_code:{" + key + "}:challenge" }

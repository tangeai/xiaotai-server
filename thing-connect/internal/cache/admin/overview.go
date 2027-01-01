package admincache

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/admin"
)

const refreshPrefix = "thingconnect:admin:overview:v1:"
const overviewPrefix = "thingconnect:admin:overview:v2:"
const overviewTimeout = 500 * time.Millisecond

type Overview struct{ client *redis.Client }

func NewOverview(client *redis.Client) *Overview {
	if client == nil {
		panic("missing overview Redis client")
	}
	return &Overview{client}
}

func (r *Overview) Get(ctx context.Context, key string) (*admin.OverviewEnvelope, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, overviewTimeout)
	defer cancel()
	pipe := r.client.TxPipeline()
	raw := pipe.Get(ctx, overviewPrefix+key)
	ttl := pipe.PTTL(ctx, overviewPrefix+key)
	_, err := pipe.Exec(ctx)
	if errors.Is(err, redis.Nil) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	if ttl.Val() <= 0 {
		return nil, 0, nil
	}
	var entry admin.OverviewEnvelope
	if err := json.Unmarshal([]byte(raw.Val()), &entry); err != nil {
		return nil, 0, err
	}
	return &entry, ttl.Val(), nil
}
func (r *Overview) Set(ctx context.Context, key string, data json.RawMessage, ttl time.Duration) error {
	raw, err := json.Marshal(admin.OverviewEnvelope{OK: true, Payload: data})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, overviewTimeout)
	defer cancel()
	return r.client.Set(ctx, overviewPrefix+key, raw, ttl).Err()
}
func (r *Overview) SetNegative(ctx context.Context, key string, ttl time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, overviewTimeout)
	defer cancel()
	return r.client.SetNX(ctx, overviewPrefix+key, `{"ok":false}`, ttl).Err()
}
func (r *Overview) AllowRefresh(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, overviewTimeout)
	defer cancel()
	return r.client.SetNX(ctx, refreshPrefix+"refresh-cd:"+key, 1, ttl).Result()
}
func (r *Overview) AllowAdminRefreshBurst(ctx context.Context, id int64, ttl time.Duration, max int) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, overviewTimeout)
	defer cancel()
	key := refreshPrefix + "refresh-user:" + strconv.FormatInt(id, 10)
	count, err := r.client.Eval(ctx, `local n=redis.call("INCR",KEYS[1])
 if n==1 then redis.call("PEXPIRE",KEYS[1],ARGV[1]) end
 return n`, []string{key}, ttl.Milliseconds()).Int()
	return count <= max, err
}

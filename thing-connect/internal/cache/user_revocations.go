package cache

import (
	"context"
	"errors"
	"strconv"

	"github.com/redis/go-redis/v9"
)

type UserRevocations struct{ Client *redis.Client }

func (r UserRevocations) Revoked(ctx context.Context, userID, issuedAt int64) (bool, error) {
	if r.Client == nil {
		return false, errors.New("user revocations: missing Redis client")
	}
	id := strconv.FormatInt(userID, 10)
	values, err := r.Client.MGet(ctx, "thingconnect:user:disabled:"+id, "thingconnect:user:revoked_after:"+id).Result()
	if err != nil {
		return false, err
	}
	return checkRevocation(values, issuedAt)
}

func checkRevocation(values []any, issuedAt int64) (bool, error) {
	if len(values) < 2 {
		return false, errors.New("user revocations: incomplete MGET response")
	}
	if values[0] != nil {
		return true, nil
	}
	if values[1] == nil {
		return false, nil
	}
	raw, _ := values[1].(string)
	revokedAfter, err := strconv.ParseInt(raw, 10, 64)
	return issuedAt <= revokedAfter, err
}

func (r UserRevocations) RevokeUserSessions(ctx context.Context, userID, at int64, disabled bool) error {
	id := strconv.FormatInt(userID, 10)
	pipe := r.Client.TxPipeline()
	pipe.Set(ctx, "thingconnect:user:revoked_after:"+id, at, 0)
	key := "thingconnect:user:disabled:" + id
	if disabled {
		pipe.Set(ctx, key, "1", 0)
	} else {
		pipe.Del(ctx, key)
	}
	_, err := pipe.Exec(ctx)
	return err
}

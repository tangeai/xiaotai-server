package cache

import (
	"context"
	"strconv"

	"github.com/redis/go-redis/v9"
)

type UserRevocations struct{ Client *redis.Client }

func (r UserRevocations) Revoked(ctx context.Context, userID, issuedAt int64) (bool, error) {
	id := strconv.FormatInt(userID, 10)
	values, err := r.Client.MGet(ctx, "thingconnect:user:disabled:"+id, "thingconnect:user:revoked_after:"+id).Result()
	if err != nil {
		return false, err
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

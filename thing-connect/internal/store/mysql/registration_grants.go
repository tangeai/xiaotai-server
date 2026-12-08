package mysql

import (
	"context"
	"time"
)

func (s *cacheStore) SetRegistrationGrant(ctx context.Context, digest string, ttl time.Duration) error {
	return s.rdb.Set(ctx, "registration_grant:"+digest, "1", ttl).Err()
}

func (s *cacheStore) ConsumeRegistrationGrant(ctx context.Context, digest string) (bool, error) {
	deleted, err := s.rdb.Del(ctx, "registration_grant:"+digest).Result()
	return deleted == 1, err
}

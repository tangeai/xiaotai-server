// Package cache creates Redis clients and infrastructure adapters.
package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/config"
)

// options makes a caller's context deadline bound both the pool wait and the
// socket read. Without ContextTimeoutEnabled go-redis waits for its own 3
// second read timeout even when the request has less time left.
func options(cfg config.RedisCfg) *redis.Options {
	cfg = cfg.WithDefaults()
	return &redis.Options{
		PoolSize:              cfg.PoolSize,
		MinIdleConns:          cfg.MinIdleConns,
		Addr:                  cfg.Addr,
		Password:              cfg.Password,
		DB:                    cfg.DB,
		ContextTimeoutEnabled: true,
		// The use case/outbox owns retries. Replaying an uncertain write here
		// could increment counters twice or multiply retries across layers.
		MaxRetries: -1,
	}
}

func newClient(cfg config.RedisCfg, opt *redis.Options) *redis.Client {
	if cfg.MasterName == "" {
		return redis.NewClient(opt)
	}
	return redis.NewFailoverClient(&redis.FailoverOptions{
		MasterName:            cfg.MasterName,
		SentinelAddrs:         cfg.SentinelAddrs,
		SentinelPassword:      cfg.SentinelPassword,
		Password:              opt.Password,
		DB:                    opt.DB,
		PoolSize:              opt.PoolSize,
		MinIdleConns:          opt.MinIdleConns,
		ContextTimeoutEnabled: opt.ContextTimeoutEnabled,
		MaxRetries:            opt.MaxRetries,
		DialTimeout:           opt.DialTimeout,
		ReadTimeout:           opt.ReadTimeout,
		WriteTimeout:          opt.WriteTimeout,
	})
}

// NewPresenceClient isolates projection traffic from the request pool. It uses
// the same validated Redis configuration as New, with a smaller fixed budget.
func NewPresenceClient(cfg config.RedisCfg) *redis.Client {
	opt := options(cfg)
	opt.PoolSize = 8
	opt.MinIdleConns = min(opt.MinIdleConns, opt.PoolSize)
	opt.DialTimeout = 2 * time.Second
	opt.ReadTimeout = 2 * time.Second
	opt.WriteTimeout = 2 * time.Second
	return newClient(cfg, opt)
}

func New(cfg config.RedisCfg) (*redis.Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	rdb := newClient(cfg, options(cfg))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("redis: ping: %w", err)
	}
	return rdb, nil
}

package ai

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strconv"
	"sync"
	"time"

	gocache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

type DeviceBindingChecker interface {
	IsDeviceBound(context.Context, string) (bool, error)
}

type TokenRoles interface {
	GetDeviceRole(context.Context, string) (string, error)
}

// TokenCounter counts attempts across roles and instances. TTL is in seconds.
type TokenCounter interface {
	CountTokenAttempt(ctx context.Context, deviceID string) (count, ttl int64, err error)
}

type TokenFetcher func(ctx context.Context, deviceID, roleID string) (peerID, token string, upstreamCode int32, upstreamMsg string, err error)

type ChatToken struct {
	PeerID string `json:"peer_id"`
	Token  string `json:"token"`
	RoleID string `json:"role_id"`
}

var ErrTokenUnbound = errors.New("设备已解绑，请重新绑定")
var ErrTokenFetch = errors.New("获取 AI 会话凭证失败：AI 云服务请求异常，请稍后重试")

type TokenRejected struct{ Code int32 }

func (e *TokenRejected) Error() string {
	return "获取 AI 会话凭证失败：AI 云服务返回错误"
}

type TokenRateLimit struct{ RetryAfter int64 }

func (e *TokenRateLimit) Error() string { return "请求过于频繁，请稍后重试" }

type Tokens struct {
	bindings    DeviceBindingChecker
	roles       TokenRoles
	counter     TokenCounter
	recordUsage func(string)
	cache       *gocache.Cache
	flights     singleflight.Group

	mu          sync.RWMutex
	generation  uint64
	defaultRole string
	fetch       TokenFetcher
}

// An interface holding a typed nil is non-nil at the composition root.
func missingTokenDependency(dep any) bool {
	v := reflect.ValueOf(dep)
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Ptr, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}

func NewTokens(bindings DeviceBindingChecker, roles TokenRoles, counter TokenCounter, defaultRole string, fetch TokenFetcher, recordUsage func(string)) (*Tokens, error) {
	if missingTokenDependency(bindings) || missingTokenDependency(roles) || missingTokenDependency(counter) || fetch == nil {
		return nil, errors.New("AI token dependencies missing")
	}
	if validator, ok := counter.(interface{ Validate() error }); ok {
		if err := validator.Validate(); err != nil {
			return nil, err
		}
	}
	return &Tokens{bindings: bindings, roles: roles, counter: counter, defaultRole: defaultRole, fetch: fetch, recordUsage: recordUsage,
		cache: gocache.New(time.Minute, 2*time.Minute)}, nil
}

func (s *Tokens) UpdateRuntime(defaultRole string, fetch TokenFetcher) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	s.defaultRole, s.fetch = defaultRole, fetch
	s.cache.Flush()
}

func (s *Tokens) Issue(ctx context.Context, deviceID string) (ChatToken, error) {
	// A cached credential can outlive the binding, even on another instance.
	bound, err := s.bindings.IsDeviceBound(ctx, deviceID)
	if err != nil {
		return ChatToken{}, err
	}
	if !bound {
		return ChatToken{}, ErrTokenUnbound
	}

	s.mu.RLock()
	generation, roleID, fetch := s.generation, s.defaultRole, s.fetch
	s.mu.RUnlock()
	if role, err := s.roles.GetDeviceRole(ctx, deviceID); err == nil && role != "" {
		roleID = role
	}
	// A cancelled lookup must not start a detached call using the default role.
	if err := ctx.Err(); err != nil {
		return ChatToken{}, err
	}
	key := strconv.FormatUint(generation, 10) + ":" + deviceID + ":" + roleID
	if value, ok := s.cache.Get(key); ok {
		return value.(ChatToken), nil
	}

	result := s.flights.DoChan(key, func() (any, error) {
		// A previous flight may have finished between the first lookup and DoChan.
		if value, ok := s.cache.Get(key); ok {
			return value, nil
		}
		// The first waiter can leave without cancelling the shared upstream call.
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		token, err := s.issueUpstream(callCtx, deviceID, roleID, fetch)
		if err != nil {
			return ChatToken{}, err
		}
		// Late results may satisfy existing waiters but cannot undo a runtime flush.
		s.mu.RLock()
		if generation == s.generation {
			s.cache.SetDefault(key, token)
		}
		s.mu.RUnlock()
		return token, nil
	})
	select {
	case <-ctx.Done():
		return ChatToken{}, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return ChatToken{}, r.Err
		}
		return r.Val.(ChatToken), nil
	}
}

func (s *Tokens) issueUpstream(ctx context.Context, deviceID, roleID string, fetch TokenFetcher) (ChatToken, error) {
	limitCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	count, ttl, err := s.counter.CountTokenAttempt(limitCtx, deviceID)
	cancel()
	if err != nil {
		slog.WarnContext(ctx, "AI token rate limit unavailable", "device_id", deviceID, "fail_open", true, "timeout", errors.Is(err, context.DeadlineExceeded))
	} else if count > 6 {
		return ChatToken{}, &TokenRateLimit{RetryAfter: max(1, ttl)}
	}

	peerID, token, code, _, err := fetch(ctx, deviceID, roleID)
	if err != nil {
		slog.WarnContext(ctx, "fetch AI chat token failed", "device_id", deviceID)
		return ChatToken{}, ErrTokenFetch
	}
	if code != 0 {
		slog.WarnContext(ctx, "AI chat token upstream rejected", "device_id", deviceID, "upstream_code", code)
		return ChatToken{}, &TokenRejected{Code: code}
	}
	if s.recordUsage != nil {
		s.recordUsage(deviceID)
	}
	return ChatToken{PeerID: peerID, Token: token, RoleID: roleID}, nil
}

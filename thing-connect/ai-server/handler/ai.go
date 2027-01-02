package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	gocache "github.com/patrickmn/go-cache"

	aichatapi "thing-connect/ai-server/tirtcapi"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/deviceauth"
	"thing-connect/internal/store"
)

// fetchFn is the function signature for fetching AI-chat credentials.
type fetchFn func(ctx context.Context, deviceID, roleID string) (peerID, token string, upstreamCode int32, upstreamMsg string, err error)

// DeviceBindingChecker reports the current binding independently of cached credentials.
type DeviceBindingChecker interface {
	IsDeviceBound(ctx context.Context, deviceID string) (bool, error)
}

// Server holds handler dependencies.
type Server struct {
	RecordUsage   func(string)
	mu            sync.RWMutex
	generation    uint64
	jwtSecret     string
	defaultRoleID string
	roleStore     store.RoleBindingStore
	bindings      DeviceBindingChecker
	cache         *gocache.Cache
	fetch         fetchFn
}

func (s *Server) UpdateRuntime(defaultRoleID, baseURL, accessKeyID, appID, secretKeyID string) {
	client := &http.Client{Timeout: 10 * time.Second}
	s.mu.Lock()
	s.generation++
	s.defaultRoleID = defaultRoleID
	s.fetch = func(ctx context.Context, deviceID, roleID string) (string, string, int32, string, error) {
		return aichatapi.PostTokenAichat(ctx, client, baseURL, accessKeyID, appID, secretKeyID, deviceID, roleID)
	}
	s.cache.Flush()
	s.mu.Unlock()
}

func (s *Server) runtime() (string, fetchFn, uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.defaultRoleID, s.fetch, s.generation
}

// NewServer creates a production Server wired to the real upstream.
func NewServer(jwtSecret, defaultRoleID, baseURL, accessKeyID, appID, secretKeyID string, roleStore store.RoleBindingStore, bindings DeviceBindingChecker) *Server {
	client := &http.Client{Timeout: 10 * time.Second}
	return &Server{
		jwtSecret:     jwtSecret,
		defaultRoleID: defaultRoleID,
		roleStore:     roleStore,
		bindings:      bindings,
		cache:         gocache.New(60*time.Second, 120*time.Second),
		fetch: func(ctx context.Context, deviceID, roleID string) (string, string, int32, string, error) {
			return aichatapi.PostTokenAichat(ctx, client, baseURL, accessKeyID, appID, secretKeyID, deviceID, roleID)
		},
	}
}

// Register mounts routes on r.
func (s *Server) Register(r *gin.Engine) {
	v1 := r.Group("/v1")
	v1.GET("/ai/token", s.getAIToken)
}

func (s *Server) getAIToken(c *gin.Context) {
	deviceID, err := deviceauth.FormalFromRequest(c, s.jwtSecret)
	if err != nil {
		apiresp.Unauthorized(c)
		return
	}

	// A cached credential can outlive the binding, even on another instance.
	if s.bindings == nil {
		apiresp.Internal(c, "AI device binding checker unavailable")
		return
	}
	isBound, err := s.bindings.IsDeviceBound(c.Request.Context(), deviceID)
	if err != nil {
		apiresp.Internal(c, "AI device binding lookup failed")
		return
	}
	if !isBound {
		apiresp.Fail(c, http.StatusGone, apiresp.CodeDevReset, "设备已解绑，请重新绑定")
		return
	}

	roleID, fetch, generation := s.runtime()
	if s.roleStore != nil {
		if bound, err := s.roleStore.GetDeviceRole(c.Request.Context(), deviceID); err == nil && bound != "" {
			roleID = bound
		}
	}
	cacheKey := strconv.FormatUint(generation, 10) + ":" + deviceID + ":" + roleID

	if cached, found := s.cache.Get(cacheKey); found {
		c.JSON(http.StatusOK, cached)
		return
	}

	// No singleflight: concurrent cache misses for the same key each call upstream.
	// Acceptable for current scale; add golang.org/x/sync/singleflight if needed.
	peerID, token, upstreamCode, upstreamMsg, err := fetch(c.Request.Context(), deviceID, roleID)
	if err != nil {
		slog.WarnContext(c.Request.Context(), "fetch AI chat token failed", "device_id", deviceID, "err", err)
		c.JSON(http.StatusOK, apiresp.JSON{Code: -1, Msg: "获取 AI 会话凭证失败：AI 云服务请求异常，请稍后重试"})
		return
	}
	if upstreamCode != 0 {
		slog.WarnContext(c.Request.Context(), "AI chat token upstream rejected", "device_id", deviceID, "upstream_code", upstreamCode, "upstream_msg", upstreamMsg)
		c.JSON(http.StatusOK, apiresp.JSON{Code: int(upstreamCode), Msg: "获取 AI 会话凭证失败：AI 云服务返回错误"})
		return
	}

	if s.RecordUsage != nil {
		s.RecordUsage(deviceID)
	}
	resp := apiresp.JSON{
		Code: apiresp.CodeOK,
		Msg:  "ok",
		Data: gin.H{
			"peer_id": peerID,
			"token":   token,
			"role_id": roleID,
		},
	}
	// Runtime replacement and cache publication share the same lock. A late
	// result may finish its original request but cannot restore old credentials.
	s.mu.RLock()
	if s.generation == generation {
		s.cache.Set(cacheKey, resp, gocache.DefaultExpiration)
	}
	s.mu.RUnlock()
	c.JSON(http.StatusOK, resp)
}

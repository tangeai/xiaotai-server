package handler

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"thing-connect/voip-server/wechat"
)

const voipNotificationDedupeTTL = 10 * time.Minute
const voipNotificationProcessing = "processing:"
const voipNotificationSending = "sending:"
const voipNotificationComplete = "done"

func voipNotificationKey(wxAppID, roomID string) string {
	return "voip:notify:" + wxAppID + ":" + roomID
}

const releaseCallGuardScript = `
local deleted = 0
for i, key in ipairs(KEYS) do
  if redis.call("GET", key) == ARGV[1] then
    deleted = deleted + redis.call("DEL", key)
  end
end
return deleted
`

func (s *Server) AcquireVoipNotification(
	ctx context.Context, wxAppID, roomID, owner string,
) (bool, error) {
	return s.rdb.SetNX(
		ctx,
		voipNotificationKey(wxAppID, roomID),
		voipNotificationProcessing+owner,
		voipNotificationDedupeTTL,
	).Result()
}

func (s *Server) IsVoipNotificationComplete(
	ctx context.Context, wxAppID, roomID string,
) (bool, error) {
	value, err := s.rdb.Get(ctx, voipNotificationKey(wxAppID, roomID)).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	return value == voipNotificationComplete, err
}

// Only the holder of the current reservation can cross the publish boundary.
// Replaying a completion must not refresh a later room's deduplication window.
const transitionNotification = `
local current = redis.call("GET", KEYS[1])
if current ~= ARGV[1] then
  if current == "done" and ARGV[2] == "done" then return 1 end
  return 0
end
redis.call("SET", KEYS[1], ARGV[2], "PX", ARGV[3])
return 1`

func (s *Server) transitionNotification(ctx context.Context, app, room, from, to string) error {
	n, err := s.rdb.Eval(ctx, transitionNotification, []string{voipNotificationKey(app, room)}, from, to, voipNotificationDedupeTTL.Milliseconds()).Int()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("voip notification reservation lost")
	}
	return nil
}

func (s *Server) BeginVoipPublish(ctx context.Context, app, room, owner string) error {
	return s.transitionNotification(ctx, app, room, voipNotificationProcessing+owner, voipNotificationSending+owner)
}

func (s *Server) CompleteVoipNotification(ctx context.Context, app, room, owner string) error {
	return s.transitionNotification(ctx, app, room, voipNotificationSending+owner, voipNotificationComplete)
}

func (s *Server) ReleaseVoipNotification(ctx context.Context, app, room, owner string, sending bool) {
	expected := voipNotificationProcessing + owner
	if sending {
		expected = voipNotificationSending + owner
	}
	if err := s.rdb.Eval(ctx, releaseCallGuardScript, []string{voipNotificationKey(app, room)}, expected).Err(); err != nil {
		slog.WarnContext(ctx, "voip notification release failed")
	}
}

// ReleaseOutgoingCallGuards ends the HTTP duplicate-request window once the
// corresponding WeChat room notification has reached the device. Incoming
// mini-program calls have no matching keys, so the same callback is harmless.
func (s *Server) ReleaseOutgoingCallGuards(
	ctx context.Context, wxAppID, deviceID, wxOpenID, callID string,
) {
	if callID == "" {
		return
	}
	_ = s.rdb.Eval(
		ctx,
		releaseCallGuardScript,
		[]string{
			deviceCallGuardKey(deviceID),
			contactCallGuardKey(wxAppID, wxOpenID),
		},
		callID,
	).Err()
}

func (s *Server) AuthorizeVoipRoom(ctx context.Context, device, openid, app, room, callID, from string, shared bool) error {
	return s.sharedCalls.AuthorizeRoom(ctx, device, openid, app, room, callID, from, shared)
}

func (s *Server) notification(c *gin.Context) {
	wxAppID := c.Param("wx_app_id")
	cfg := s.Config()
	app, ok := cfg.WxAppFor(wxAppID)
	if !ok {
		slog.WarnContext(c.Request.Context(), "voip notify rejected", "stage", "resolve_app", "reason", "app_not_configured", "wechat_errcode", wechat.ErrCodeWxaAppNotConfigured)
		c.JSON(200, gin.H{"errcode": wechat.ErrCodeWxaAppNotConfigured, "errmsg": "未配置微信应用"})
		return
	}

	appCfg := wechat.WxAppCfg{
		AppID:          wxAppID,
		AppSecret:      app.Secret,
		Token:          app.Token,
		EncodingAESKey: app.EncodingAESKey,
		ModelID:        app.ModelID,
	}
	tirtcCfg := wechat.TirtcServerCfg{
		BaseURL:   cfg.Tirtc.Endpoint,
		AccessID:  cfg.Tirtc.AccessKeyID,
		AppID:     cfg.Tirtc.AppID,
		SecretKey: cfg.Tirtc.SecretKeyID,
	}
	wechat.HandleNotification(c, wxAppID, appCfg, tirtcCfg, s.broker, s, cfg.ProxyEndpointFor)
}

func (s *Server) RecordIncomingCall(deviceID string) {
	if s.RecordUsage != nil {
		s.RecordUsage(deviceID, "inbound")
	}
}

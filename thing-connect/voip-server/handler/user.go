package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"thing-connect/internal/userauth"
	"thing-connect/internal/voip"
	"thing-connect/voip-server/apiresp"
)

const wxLoginBindingTTL = 24 * time.Hour

func wxLoginBindingKey(userID int64, wxAppID string) string {
	return fmt.Sprintf("voip:wx-login:%d:%s", userID, wxAppID)
}

func (s *Server) userOwnsDevice(ctx context.Context, userID int64, deviceID string) (bool, error) {
	var owned bool
	if err := s.db.GetContext(ctx, &owned,
		`SELECT EXISTS(
		   SELECT 1 FROM device_bind WHERE device_id=? AND user_id=?
		 )`, deviceID, userID); err != nil {
		return false, err
	}
	return owned, nil
}

func (s *Server) requireOwnedDevice(c *gin.Context, deviceID string) bool {
	owned, err := s.userOwnsDevice(c.Request.Context(), userauth.UserID(c), deviceID)
	if err != nil {
		apiresp.Fail(c, apiresp.ErrInternal, "check device ownership: "+err.Error())
		return false
	}
	if !owned {
		apiresp.Fail(c, apiresp.ErrForbidden, "设备不属于当前用户")
		return false
	}
	return true
}

func writeAuthorizationError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, voip.ErrAuthorizationForbidden):
		apiresp.Fail(c, apiresp.ErrForbidden, "当前账号没有该设备的微信授权权限")
	case errors.Is(err, voip.ErrAuthorizationIdentity):
		apiresp.Fail(c, apiresp.ErrForbidden, "该微信身份已与此设备的其他账号授权关联")
	case errors.Is(err, voip.ErrAuthorizationDeviceName):
		apiresp.Fail(c, apiresp.ErrBadParam, "授权名称与当前设备名称不一致，请重新获取票据")
	default:
		apiresp.Fail(c, apiresp.ErrInternal, "设备微信授权暂不可用，请稍后重试")
	}
}

func (s *Server) verifyWeChatLogin(ctx context.Context, userID int64, wxAppID, wxOpenID string) (bool, error) {
	expected, err := s.rdb.Get(ctx, wxLoginBindingKey(userID, wxAppID)).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return expected == wxOpenID, nil
}

func (s *Server) currentWeChatOpenID(ctx context.Context, userID int64, wxAppID string) (string, error) {
	return s.rdb.Get(ctx, wxLoginBindingKey(userID, wxAppID)).Result()
}

// ── /v1/voip/user/sn-ticket ──────────────────────────────────────────────────

func (s *Server) postSnTicket(c *gin.Context) {
	var req struct {
		DeviceID string `json:"device_id"`
		WxAppID  string `json:"wx_app_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresp.Fail(c, apiresp.ErrBadParam, "请求参数格式错误，请检查必填字段和字段类型")
		return
	}
	if req.DeviceID == "" {
		apiresp.Fail(c, apiresp.ErrBadParam, "缺少 device_id")
		return
	}
	userID := userauth.UserID(c)
	grant, err := s.authorizations.GrantForUser(c.Request.Context(), req.DeviceID, userID)
	if err != nil {
		writeAuthorizationError(c, err)
		return
	}
	deviceName := strings.TrimSpace(grant.Name)
	if deviceName == "" {
		// Compatibility with deployed mini-programs and existing bindings.
		// New clients ask the user to name the device before authorization;
		// old clients can keep authorizing with the device SN as the name.
		deviceName = req.DeviceID
	}
	wxAppID := req.WxAppID
	if wxAppID == "" {
		wxAppID = s.Config().DefaultVoipAppID()
	}
	app, ok := s.Config().WxAppFor(wxAppID)
	if !ok || app.Secret == "" || app.ModelID == "" {
		apiresp.Fail(c, apiresp.ErrWechatCfg, "未配置微信应用或 model_id")
		return
	}
	var ticket string
	err = s.withAccessToken(c.Request.Context(), wxAppID, app.Secret, s.refresh, func(accessToken string) error {
		var callErr error
		ticket, callErr = s.snTicket(c.Request.Context(), accessToken, req.DeviceID, app.ModelID)
		return callErr
	})
	if err != nil {
		apiresp.Fail(c, apiresp.ErrWechatAPI, err.Error())
		return
	}
	current, err := s.authorizations.GrantForUser(c.Request.Context(), req.DeviceID, userID)
	if err != nil {
		writeAuthorizationError(c, err)
		return
	}
	if current.ShareID != grant.ShareID {
		writeAuthorizationError(c, voip.ErrAuthorizationForbidden)
		return
	}
	apiresp.OK(c, gin.H{"sn_ticket": ticket, "device_name": deviceName, "model_id": app.ModelID})
}

// ── /v1/voip/user/wechat-mini-login ──────────────────────────────────────────

func (s *Server) postWeChatMiniLogin(c *gin.Context) {
	var req struct {
		Code    string `json:"code"`
		WxAppID string `json:"wx_app_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresp.Fail(c, apiresp.ErrBadParam, "请求参数格式错误，请检查必填字段和字段类型")
		return
	}
	if req.Code == "" {
		apiresp.Fail(c, apiresp.ErrBadParam, "缺少 code")
		return
	}
	wxAppID := req.WxAppID
	if wxAppID == "" {
		wxAppID = s.Config().DefaultVoipAppID()
	}
	app, ok := s.Config().WxAppFor(wxAppID)
	if !ok {
		apiresp.Fail(c, apiresp.ErrWechatCfg, "未配置微信应用")
		return
	}
	openid, err := s.miniLogin(c.Request.Context(), wxAppID, app.Secret, req.Code)
	if err != nil {
		apiresp.Fail(c, apiresp.ErrWechatAPI, err.Error())
		return
	}
	userID := userauth.UserID(c)
	if err := s.rdb.Set(c.Request.Context(), wxLoginBindingKey(userID, wxAppID), openid, wxLoginBindingTTL).Err(); err != nil {
		apiresp.Fail(c, apiresp.ErrInternal, "save wechat login: "+err.Error())
		return
	}
	apiresp.OK(c, gin.H{"wx_user_openid": openid})
}

// ── /v1/voip/user/cancel ─────────────────────────────────────────────────────

func (s *Server) postSharedCallTicket(c *gin.Context) {
	var req struct {
		DeviceID string `json:"device_id" binding:"required"`
		WxAppID  string `json:"wx_app_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresp.Fail(c, apiresp.ErrBadParam, "请填写设备 ID 和微信应用 ID")
		return
	}
	user := userauth.UserID(c)
	openid, err := s.currentWeChatOpenID(c.Request.Context(), user, req.WxAppID)
	if err != nil {
		if errors.Is(err, redis.Nil) {
			apiresp.Fail(c, apiresp.ErrWechatLoginInvalid, "需要先完成微信登录")
		} else {
			apiresp.Fail(c, apiresp.ErrInternal, "微信登录状态暂不可用，请稍后重试")
		}
		return
	}
	id, err := s.sharedCalls.IssueMiniProgramTicket(c.Request.Context(), req.DeviceID, openid, req.WxAppID, user)
	if err != nil {
		writeAuthorizationError(c, err)
		return
	}
	apiresp.OK(c, gin.H{"call_id": id, "wx_open_id": openid})
}

func (s *Server) postUserCancel(c *gin.Context) {
	var req struct {
		DeviceID string `json:"device_id"`
		WxRoomID string `json:"wx_room_id"`
		WxAppID  string `json:"wx_app_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresp.Fail(c, apiresp.ErrBadParam, "请求参数格式错误，请检查必填字段和字段类型")
		return
	}
	if req.DeviceID == "" {
		apiresp.Fail(c, apiresp.ErrBadParam, "缺少 device_id")
		return
	}
	userID := userauth.UserID(c)
	grant, err := s.authorizations.GrantForUser(c.Request.Context(), req.DeviceID, userID)
	if err != nil {
		writeAuthorizationError(c, err)
		return
	}
	if grant.ShareID > 0 {
		if req.WxAppID == "" || req.WxRoomID == "" || len(req.WxRoomID) > 128 {
			apiresp.Fail(c, apiresp.ErrBadParam, "请填写有效的微信应用 ID 和房间 ID")
			return
		}
		openid, err := s.currentWeChatOpenID(c.Request.Context(), userID, req.WxAppID)
		if errors.Is(err, redis.Nil) {
			apiresp.Fail(c, apiresp.ErrWechatLoginInvalid, "需要先完成微信登录")
			return
		}
		if err == nil {
			err = s.sharedRooms.RequestCancel(c.Request.Context(), voip.SharedRoom{
				AppID: req.WxAppID, RoomID: req.WxRoomID, DeviceID: req.DeviceID, OpenID: openid, ShareID: grant.ShareID,
			})
		}
		if errors.Is(err, voip.ErrSharedCallUnavailable) {
			writeAuthorizationError(c, voip.ErrAuthorizationForbidden)
		} else if err != nil {
			apiresp.Fail(c, apiresp.ErrInternal, "微信通话暂不可用，请稍后重试")
		} else {
			apiresp.OK(c, nil)
		}
		return
	}
	topic := "device/sn_" + req.DeviceID + "/notify"
	envelope := map[string]any{
		"type":    "call_cancel",
		"channel": "wx",
		"payload": map[string]any{"wx_room_id": req.WxRoomID},
	}
	if err := s.broker.PublishContext(c.Request.Context(), topic, 1, envelope); err != nil {
		slog.ErrorContext(c.Request.Context(), "user-cancel publish failed",
			"user_id", userID, "device_id", req.DeviceID, "err", err)
		apiresp.Fail(c, apiresp.ErrInternal, "publish: "+err.Error())
		return
	}
	apiresp.OK(c, nil)
}

// ── /v1/voip/user/auth-list ──────────────────────────────────────────────────

func (s *Server) getUserAuthList(c *gin.Context) {
	userID := userauth.UserID(c)
	wxAppID := c.Query("wx_app_id")
	if wxAppID == "" {
		wxAppID = s.Config().DefaultVoipAppID()
	}

	wxOpenID, err := s.rdb.Get(
		c.Request.Context(),
		wxLoginBindingKey(userID, wxAppID),
	).Result()
	if errors.Is(err, redis.Nil) {
		apiresp.Fail(c, apiresp.ErrWechatLoginInvalid, "需要先完成微信登录")
		return
	}
	if err != nil {
		apiresp.Fail(c, apiresp.ErrInternal, "get wechat login: "+err.Error())
		return
	}

	list, err := s.authorizations.ListUserAuthorizations(c.Request.Context(), wxAppID, wxOpenID, userID)
	if err != nil {
		writeAuthorizationError(c, err)
		return
	}

	apiresp.OK(c, gin.H{"list": list})
}

func (s *Server) getUserContactRemark(c *gin.Context) {
	userID := userauth.UserID(c)
	wxAppID := c.Query("wx_app_id")
	if wxAppID == "" {
		wxAppID = s.Config().DefaultVoipAppID()
	}
	wxOpenID, err := s.currentWeChatOpenID(c.Request.Context(), userID, wxAppID)
	if errors.Is(err, redis.Nil) {
		apiresp.Fail(c, apiresp.ErrWechatLoginInvalid, "需要先完成微信登录")
		return
	}
	if err != nil {
		apiresp.Fail(c, apiresp.ErrInternal, "get wechat login: "+err.Error())
		return
	}
	apiresp.OK(c, gin.H{"wx_open_id": wxOpenID, "remark": ""})
}

func (s *Server) putUserContactRemark(c *gin.Context) {
	apiresp.Fail(c, apiresp.ErrForbidden, "请在控制台联系人列表中修改备注")
}

func (s *Server) getUserVoipContacts(c *gin.Context) {
	deviceID := c.Query("device_id")
	if deviceID == "" {
		apiresp.Fail(c, apiresp.ErrBadParam, "缺少 device_id")
		return
	}
	if !s.requireOwnedDevice(c, deviceID) {
		return
	}

	list, err := s.listDeviceVoipContacts(c.Request.Context(), deviceID)
	if err != nil {
		apiresp.Fail(c, apiresp.ErrInternal, "query contacts: "+err.Error())
		return
	}
	apiresp.OK(c, gin.H{"contacts": list})
}

// ── /v1/voip/user/report-auth ────────────────────────────────────────────────

func (s *Server) postReportAuth(c *gin.Context) {
	var req struct {
		DeviceID             string `json:"device_id"`
		WxAppID              string `json:"wx_app_id"`
		WxModelID            string `json:"wx_model_id"`
		WxOpenID             string `json:"wx_open_id"`
		Remark               string `json:"remark"`
		DeviceName           string `json:"device_name"`
		AuthorizationCreated bool   `json:"authorization_created"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresp.Fail(c, apiresp.ErrBadParam, "请求参数格式错误，请检查必填字段和字段类型")
		return
	}
	if req.DeviceID == "" || req.WxOpenID == "" {
		apiresp.Fail(c, apiresp.ErrBadParam, "缺少 device_id 或 wx_open_id")
		return
	}
	// Legacy remark is accepted but does not modify device-owned names.
	deviceName := strings.TrimSpace(req.DeviceName)
	if deviceName != "" && utf8.RuneCountInString(deviceName) > 13 {
		apiresp.Fail(c, apiresp.ErrBadParam, "device_name 不能超过 13 个字符")
		return
	}
	if deviceName == "" {
		// Compatibility with deployed mini-programs, which authorized with the
		// device SN before business device names were introduced.
		deviceName = req.DeviceID
	}
	userID := userauth.UserID(c)
	wxAppID := req.WxAppID
	if wxAppID == "" {
		wxAppID = s.Config().DefaultVoipAppID()
	}
	validLogin, err := s.verifyWeChatLogin(c.Request.Context(), userID, wxAppID, req.WxOpenID)
	if err != nil {
		apiresp.Fail(c, apiresp.ErrInternal, "verify wechat login: "+err.Error())
		return
	}
	if !validLogin {
		apiresp.Fail(c, apiresp.ErrWechatLoginInvalid, "需要先完成微信登录，或 wx_open_id 与当前登录用户不一致")
		return
	}
	wxModelID := req.WxModelID
	if wxModelID == "" {
		if app, ok := s.Config().WxAppFor(wxAppID); ok {
			wxModelID = app.ModelID
		}
	}

	authChanged, err := s.authorizations.SaveAuthorization(c.Request.Context(), voip.AuthorizationInput{
		DeviceID: req.DeviceID, OpenID: req.WxOpenID, AppID: wxAppID, ModelID: wxModelID, DeviceName: deviceName,
		UserID: userID, Created: req.AuthorizationCreated,
	})
	if err != nil {
		writeAuthorizationError(c, err)
		return
	}

	if authChanged {
		s.publishAuthUpdate(c.Request.Context(), req.DeviceID)
	}
	apiresp.OK(c, nil)
}

// ── /v1/voip/user/delete-auth ────────────────────────────────────────────────

func (s *Server) postDeleteAuth(c *gin.Context) {
	var req struct {
		DeviceID string `json:"device_id"`
		WxAppID  string `json:"wx_app_id"`
		WxOpenID string `json:"wx_open_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresp.Fail(c, apiresp.ErrBadParam, "请求参数格式错误，请检查必填字段和字段类型")
		return
	}
	if req.DeviceID == "" || req.WxOpenID == "" {
		apiresp.Fail(c, apiresp.ErrBadParam, "缺少 device_id 或 wx_open_id")
		return
	}
	userID := userauth.UserID(c)
	wxAppID := req.WxAppID
	if wxAppID == "" {
		wxAppID = s.Config().DefaultVoipAppID()
	}
	validLogin, err := s.verifyWeChatLogin(c.Request.Context(), userID, wxAppID, req.WxOpenID)
	if err != nil {
		apiresp.Fail(c, apiresp.ErrInternal, "verify wechat login: "+err.Error())
		return
	}
	if !validLogin {
		apiresp.Fail(c, apiresp.ErrWechatLoginInvalid, "需要先完成微信登录，或 wx_open_id 与当前登录用户不一致")
		return
	}

	removed, err := s.authorizations.DeleteAuthorization(c.Request.Context(), req.DeviceID, req.WxOpenID, wxAppID, userID)
	if err != nil {
		writeAuthorizationError(c, err)
		return
	}
	if removed {
		s.publishAuthUpdate(c.Request.Context(), req.DeviceID)
	}

	apiresp.OK(c, nil)
}

// publishAuthUpdate gives the committed authorization change a short,
// best-effort notification budget independent of the request lifetime.
func (s *Server) publishAuthUpdate(ctx context.Context, deviceID string) {
	if s.broker == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	topic := "device/sn_" + deviceID + "/notify"
	envelope := map[string]any{
		"type":    "callers_update",
		"channel": "wx",
		"payload": map[string]any{},
	}
	if err := s.broker.PublishContext(ctx, topic, 1, envelope); err != nil {
		slog.ErrorContext(ctx, "publishAuthUpdate failed", "device_id", deviceID, "err", err)
	}
}

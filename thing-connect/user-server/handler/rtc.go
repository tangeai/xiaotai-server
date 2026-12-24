package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/devicewatch"
	"thing-connect/internal/playercontrols"
	"thing-connect/internal/service"
	"thing-connect/internal/tirtcapi"

	"github.com/gin-gonic/gin"
)

var tirtcAppID string
var tirtcAccessKeyID string
var tirtcSecretKeyID string
var tirtcEndpoint string
var tirtcMu sync.RWMutex

func SetTirtcCredentials(appID, accessKeyID, secretKeyID, endpoint string) {
	tirtcMu.Lock()
	defer tirtcMu.Unlock()
	tirtcAppID = appID
	tirtcAccessKeyID = accessKeyID
	tirtcSecretKeyID = secretKeyID
	tirtcEndpoint = endpoint
}

// GET /v1/user/device/rtc-token?device_id=xxx
func (s *Server) getRtcToken(c *gin.Context) {
	deviceID := c.Query("device_id")
	if deviceID == "" {
		apiresp.BadParam(c, "缺少 device_id")
		return
	}

	userID := currentUserID(c)
	tirtcMu.RLock()
	appID, accessKeyID, secretKeyID, endpoint := tirtcAppID, tirtcAccessKeyID, tirtcSecretKeyID, tirtcEndpoint
	tirtcMu.RUnlock()

	ok, err := s.bindSvc.ExistsUserDevice(c.Request.Context(), deviceID, userID)
	if err != nil {
		apiresp.FromError(c, err)
		return
	}
	if !ok {
		apiresp.Fail(c, 403, 40300, "设备不存在或不属于当前用户")
		return
	}

	gpool, err := s.bindSvc.GetDeviceKey(c.Request.Context(), deviceID)
	if err != nil {
		apiresp.FromError(c, err)
		return
	}

	token, err := tirtcapi.BuildDeviceToken(accessKeyID, secretKeyID, gpool.DeviceKey, deviceID)
	if err != nil {
		apiresp.Internal(c, "failed to build token")
		return
	}

	// Still issue the token even if the device is mid device-to-device call —
	// just let the caller know, so H5 can decide whether to warn the user or
	// attempt the connection anyway.
	inCall, err := s.bindSvc.IsInCall(c.Request.Context(), deviceID)
	if err != nil {
		apiresp.FromError(c, err)
		return
	}

	var profiles map[string]map[string]json.RawMessage
	if s.profileSvc != nil {
		profiles = s.profileSvc.OptionalPublicSnapshot(c.Request.Context(), deviceID)
	}
	apiresp.OK(c, buildRtcTokenData(token, appID, endpoint, inCall, profiles))
}

// buildRtcTokenData assembles the rtc-token response payload. profiles is
// omitted (never null) when nil.
func buildRtcTokenData(token, appID, endpoint string, inCall bool, profiles map[string]map[string]json.RawMessage) gin.H {
	data := gin.H{
		"token":    token,
		"app_id":   appID,
		"endpoint": endpoint,
		"in_call":  inCall,
	}
	if profiles != nil {
		data["profiles"] = profiles
	}
	return data
}

func RegisterDeviceWatch(r *gin.Engine, auth gin.HandlerFunc, watch *devicewatch.Service, bind *service.BindService, profiles *deviceprofile.Service, controls *playercontrols.Service) {
	r.POST("/v1/user/device/watch", auth, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var input struct {
			Device string `json:"device_id"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if c.ShouldBindJSON(&input) != nil || input.Device == "" || len(input.Device) > 64 {
			apiresp.BadParam(c, "请提供有效的设备编号")
			return
		}
		ctx := c.Request.Context()
		access, err := watch.Open(ctx, input.Device, currentUserID(c))
		if errors.Is(err, devicewatch.ErrDenied) {
			apiresp.Fail(c, http.StatusForbidden, 40300, "当前账号或设备暂不支持实时查看")
			return
		}
		if err != nil {
			apiresp.Internal(c, "暂时无法核验观看权限")
			return
		}
		tirtcMu.RLock()
		appID, accessKeyID, secretKeyID, endpoint := tirtcAppID, tirtcAccessKeyID, tirtcSecretKeyID, tirtcEndpoint
		tirtcMu.RUnlock()

		lifetime := time.Hour
		if access.Gated {
			lifetime = devicewatch.GrantTTL
		}
		token, err := tirtcapi.BuildDeviceTokenFor(accessKeyID, secretKeyID, access.DeviceKey, input.Device, lifetime)
		if err != nil {
			apiresp.Internal(c, "暂时无法生成实时查看票据")
			return
		}
		inCall, err := bind.IsInCall(ctx, input.Device)
		if err != nil {
			apiresp.FromError(c, err)
			return
		}
		snapshot := profiles.OptionalPublicSnapshot(ctx, input.Device)
		data := buildRtcTokenData(token, appID, endpoint, inCall, snapshot)
		data["player_controls"] = controls.Watch(ctx, input.Device, access.BindingRevision, access.IsOwner, snapshot["stream"]["controls"])
		data["device_name"] = access.DeviceName
		if access.Gated {
			data["watch_grant"] = access.Grant
		}
		apiresp.OK(c, data)
	})
}

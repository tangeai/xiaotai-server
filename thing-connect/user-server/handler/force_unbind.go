package handler

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/service"
)

// RegisterForceUnbind exposes the owner-checked reset only to internal callers.
func RegisterForceUnbind(r *gin.Engine, key string, bind *service.BindService, targets []string) {
	if bind == nil {
		panic("force unbind requires a bind service")
	}
	cleanupTargets := append([]string{}, targets...)
	r.POST("/v1/internal/devices/force-unbind", func(c *gin.Context) {
		keys := c.Request.Header.Values("X-Internal-Key")
		if strings.TrimSpace(key) == "" || len(keys) != 1 || subtle.ConstantTimeCompare([]byte(keys[0]), []byte(key)) != 1 {
			apiresp.Fail(c, http.StatusForbidden, 40301, "内部服务凭证无效")
			return
		}
		var req struct {
			DeviceID       string `json:"device_id"`
			ExpectedUserID int64  `json:"expected_user_id"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.ExpectedUserID <= 0 {
			apiresp.BadParam(c, "请提供非空设备 ID 和正整数用户 ID")
			return
		}
		deviceID := strings.TrimSpace(req.DeviceID)
		if deviceID == "" || utf8.RuneCountInString(deviceID) > 64 {
			apiresp.BadParam(c, "设备 ID 长度应为 1 至 64 个字符")
			return
		}
		err := bind.ForceResetWithCleanup(c.Request.Context(), deviceID, req.ExpectedUserID, cleanupTargets)
		switch {
		case errors.Is(err, service.ErrDeviceNotFound):
			apiresp.Fail(c, http.StatusNotFound, 404, "设备不存在")
		case errors.Is(err, service.ErrBindingChanged):
			apiresp.Fail(c, http.StatusConflict, 409, "设备归属已变化，请刷新后重试")
		case err != nil:
			apiresp.Internal(c, err.Error())
		default:
			apiresp.OK(c, gin.H{"device_id": deviceID, "unbound": true, "cleanup_targets": cleanupTargets})
		}
	})
}

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/deviceprofile"
)

type ProfileReporter interface {
	ReportDevice(context.Context, string, deviceprofile.ReportInput) error
}

func RegisterDeviceProfile(r *gin.Engine, reporter ProfileReporter, secret string) {
	r.POST("/v1/device/profile", func(c *gin.Context) {
		deviceID, ok := deviceIdentity(c, secret)
		if !ok {
			return
		}
		var err error
		var req struct {
			deviceprofile.ReportInput
			FirmwareVersion json.RawMessage `json:"firmware_version"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024)
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err = decoder.Decode(&req); err != nil {
			apiresp.BadParam(c, "媒体能力请求格式错误，正文不得超过 16 KiB")
			return
		}
		if req.FirmwareVersion != nil {
			var value *string
			if json.Unmarshal(req.FirmwareVersion, &value) != nil || value == nil {
				apiresp.BadParam(c, "firmware_version 须为 x.y.z 格式的字符串")
				return
			}
			req.ReportInput.FirmwareVersion = value
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			apiresp.BadParam(c, "请求正文只能包含一个 JSON 对象")
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		if err = reporter.ReportDevice(ctx, deviceID, req.ReportInput); err != nil {
			if errors.Is(err, deviceprofile.ErrInvalid) {
				apiresp.BadParam(c, err.Error())
				return
			}
			if errors.Is(err, deviceprofile.ErrUnbound) {
				apiresp.Fail(c, http.StatusGone, apiresp.CodeDevReset, "设备已解绑，请重新绑定")
				return
			}
			apiresp.FromError(c, err)
			return
		}
		apiresp.OK(c, nil)
	})
}

func deviceIdentity(c *gin.Context, secret string) (string, bool) {
	auth := c.GetHeader("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		apiresp.Unauthorized(c)
		return "", false
	}
	token, err := jwt.Parse(strings.TrimPrefix(auth, "Bearer "), func(*jwt.Token) (any, error) { return []byte(secret), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !token.Valid {
		apiresp.Unauthorized(c)
		return "", false
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		apiresp.Unauthorized(c)
		return "", false
	}
	_, hasUserClaim := claims["user_id"]
	deviceID, _ := claims["device_id"].(string)
	if deviceID == "" || len(deviceID) > 64 || strings.HasPrefix(deviceID, "tmp_") || hasUserClaim {
		apiresp.Unauthorized(c)
		return "", false
	}
	return deviceID, true
}

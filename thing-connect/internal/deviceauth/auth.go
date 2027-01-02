// Package deviceauth authenticates formal devices and temporary TTS clients.
package deviceauth

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/bearer"
)

var ErrUnauthorized = errors.New("deviceauth: unauthorized")

func ParseFormal(raw, secret string) (string, error) {
	return identity(bearer.Verify(raw, secret), false)
}

// ParseTemp is only for the TTS request paired with a provisioning code.
func ParseTemp(raw, secret string) (string, error) {
	return identity(bearer.Verify(raw, secret), true)
}

func identity(claims map[string]any, temporary bool) (string, error) {
	id, _ := claims["device_id"].(string)
	_, mixed := claims["user_id"]
	suffix, isTemp := strings.CutPrefix(id, "tmp_")
	if mixed || id == "" || len(id) > 64 || isTemp != temporary || (isTemp && suffix == "") {
		return "", ErrUnauthorized
	}
	return id, nil
}

func FormalFromRequest(c *gin.Context, secret string) (string, error) {
	return identity(bearer.Request(c, secret), false)
}

func Middleware(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims := bearer.Request(c, secret)
		id, err := identity(claims, false)
		if err != nil {
			msg := "设备登录凭证无效或已过期"
			if bearer.Token(c) == "" {
				msg = "缺少设备登录凭证"
			} else if value, _ := claims["device_id"].(string); claims != nil && value == "" {
				msg = "设备登录凭证缺少 device_id"
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": msg})
			return
		}
		c.Set("device_id", id)
		c.Next()
	}
}

func DeviceID(c *gin.Context) string { return c.GetString("device_id") }

// Package userauth verifies user identity and account state across services.
package userauth

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/bearer"
)

var ErrUnauthorized = errors.New("userauth: unauthorized")

type Claims struct {
	UserID       int64
	AuthRevision int64
	IssuedAt     int64
}

func Parse(raw, secret string) (Claims, error) {
	return identity(bearer.Verify(raw, secret))
}

func FromRequest(c *gin.Context, secret string) (Claims, error) {
	return identity(bearer.Request(c, secret))
}

// Preserve integer precision all the way from the JSON decoder.
func integer(value any) (int64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	n, err := number.Int64()
	return n, err == nil
}

func identity(values map[string]any) (Claims, error) {
	_, mixed := values["device_id"]
	uid, ok := integer(values["user_id"])
	if mixed || !ok || uid <= 0 {
		return Claims{}, ErrUnauthorized
	}
	// Tokens issued before account revocation carry the initial revision.
	claims := Claims{UserID: uid, AuthRevision: 1}
	if raw, exists := values["auth_revision"]; exists {
		claims.AuthRevision, ok = integer(raw)
		if !ok || claims.AuthRevision <= 0 {
			return Claims{}, ErrUnauthorized
		}
	}
	if raw, exists := values["iat"]; exists {
		claims.IssuedAt, ok = integer(raw)
		if !ok || claims.IssuedAt < 0 {
			return Claims{}, ErrUnauthorized
		}
	}
	return claims, nil
}

func unauthorized(c *gin.Context) {
	apiresp.Unauthorized(c)
	c.Abort()
}

func Middleware(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, err := FromRequest(c, secret)
		if err != nil {
			unauthorized(c)
			return
		}
		c.Set("user_id", claims.UserID)
		c.Next()
	}
}

// CallMiddleware preserves the call and VoIP authentication messages.
func CallMiddleware(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		values := bearer.Request(c, secret)
		claims, err := identity(values)
		if err != nil {
			msg := "用户登录凭证无效或已过期"
			if bearer.Token(c) == "" {
				msg = "缺少用户登录凭证"
			} else if _, ok := values["user_id"].(json.Number); values != nil && !ok {
				msg = "用户登录凭证缺少 user_id"
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": msg})
			return
		}
		c.Set("user_id", claims.UserID)
		c.Next()
	}
}

func UserID(c *gin.Context) int64 { return c.GetInt64("user_id") }

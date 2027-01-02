// Package bearer verifies business JWTs. The device and user packages own
// identity validation. Admin tokens use an independent issuer and key.
package bearer

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func Token(c *gin.Context) string {
	raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return raw
}

func Verify(raw, secret string) jwt.MapClaims {
	if raw == "" || secret == "" {
		return nil
	}
	token, err := jwt.Parse(raw, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired(), jwt.WithJSONNumber())
	if err != nil || !token.Valid {
		return nil
	}
	claims, _ := token.Claims.(jwt.MapClaims)
	return claims
}

// Request shares one verification (including failure) across the account
// guard and route middleware. Bind it to both inputs, keeping credentials
// out of printable Gin context values. Callers treat claims as read-only.
func Request(c *gin.Context, secret string) jwt.MapClaims {
	const key = "thing-connect/bearer"
	raw := Token(c)
	if raw == "" {
		return nil
	}
	cached, _ := c.Get(key)
	if verify, ok := cached.(verification); ok {
		if claims, match := verify(raw, secret); match {
			return claims
		}
	}
	claims := Verify(raw, secret)
	c.Set(key, verification(func(token, signingKey string) (jwt.MapClaims, bool) {
		return claims, token == raw && signingKey == secret
	}))
	return claims
}

type verification func(string, string) (jwt.MapClaims, bool)

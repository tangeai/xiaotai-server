package handler

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"thing-connect/internal/push"
)

func TestPushUserIdentity(t *testing.T) {
	r := gin.New()
	Register(r, func() *push.Service { t.Fatal("unexpected service call"); return nil }, "internal", "fixture")
	exp := time.Now().Add(time.Hour).Unix()
	for _, tc := range []struct {
		values jwt.MapClaims
		status int
	}{
		{jwt.MapClaims{"user_id": 1, "exp": exp}, 400}, // reaches kind validation
		{jwt.MapClaims{"user_id": 1}, 401},
		{jwt.MapClaims{"user_id": 1, "device_id": nil, "exp": exp}, 401},
		{jwt.MapClaims{"user_id": 1.1, "exp": exp}, 401},
		{jwt.MapClaims{"device_id": "dev", "exp": exp}, 401},
	} {
		raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, tc.values).SignedString([]byte("fixture"))
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/v1/push/user/preferences/dev/invalid", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("HTTP %d want %d", w.Code, tc.status)
		}
	}
}

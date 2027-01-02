package userauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"thing-connect/internal/deviceauth"
)

const testJWTSecret = "test-jwt-secret"

type accountState struct {
	Status       int8
	AuthRevision int64
}
type fakeStateGetter struct {
	state accountState
	calls int
}

func (f *fakeStateGetter) UserAuthState(context.Context, int64) (int8, int64, error) {
	f.calls++
	return f.state.Status, f.state.AuthRevision, nil
}

func TestEnforceStateLegacyTokenCompatibility(t *testing.T) {
	tests := []struct {
		name       string
		claims     jwt.MapClaims
		state      accountState
		wantStatus int
		wantCalls  int
	}{
		{
			name: "legacy token stays valid at initial revision", claims: jwt.MapClaims{"user_id": 7},
			state: accountState{Status: 1, AuthRevision: 1}, wantStatus: http.StatusOK, wantCalls: 1,
		},
		{
			name: "legacy token is revoked after account change", claims: jwt.MapClaims{"user_id": 7},
			state: accountState{Status: 1, AuthRevision: 2}, wantStatus: http.StatusUnauthorized, wantCalls: 1,
		},
		{
			name: "current token follows its revision", claims: jwt.MapClaims{"user_id": 7, "auth_revision": 2},
			state: accountState{Status: 1, AuthRevision: 2}, wantStatus: http.StatusOK, wantCalls: 1,
		},
		{
			name: "disabled account is rejected", claims: jwt.MapClaims{"user_id": 7},
			state: accountState{Status: 0, AuthRevision: 1}, wantStatus: http.StatusUnauthorized, wantCalls: 1,
		},
		{
			name: "mixed identity is left to the route", claims: jwt.MapClaims{"user_id": 7, "device_id": nil}, wantStatus: http.StatusUnauthorized, wantCalls: 0,
		},
		{
			name: "device token bypasses user state", claims: jwt.MapClaims{"device_id": "dev-1"},
			state: accountState{Status: 1, AuthRevision: 1}, wantStatus: http.StatusOK, wantCalls: 0,
		},
	}

	gin.SetMode(gin.TestMode)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			getter := &fakeStateGetter{state: test.state}
			router := gin.New()
			router.Use(EnforceState(getter, testJWTSecret))
			if _, device := test.claims["device_id"]; device {
				router.GET("/protected", deviceauth.Middleware(testJWTSecret), func(c *gin.Context) { c.Status(http.StatusOK) })
			} else {
				router.GET("/protected", Middleware(testJWTSecret), func(c *gin.Context) { c.Status(http.StatusOK) })
			}

			test.claims["exp"] = time.Now().Add(time.Hour).Unix()
			token := jwt.NewWithClaims(jwt.SigningMethodHS256, test.claims)
			signed, err := token.SignedString([]byte(testJWTSecret))
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			request.Header.Set("Authorization", "Bearer "+signed)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, test.wantStatus, response.Body.String())
			}
			if getter.calls != test.wantCalls {
				t.Fatalf("state lookups = %d, want %d", getter.calls, test.wantCalls)
			}
		})
	}
}

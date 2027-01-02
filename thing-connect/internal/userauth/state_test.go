package userauth

import (
	"context"
	"errors"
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

func signedHeader(t *testing.T, method jwt.SigningMethod, claims jwt.MapClaims) string {
	t.Helper()
	raw, err := jwt.NewWithClaims(method, claims).SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return "Bearer " + raw
}

func TestEnforceStateDelegatesToRoutes(t *testing.T) {
	future := time.Now().Add(time.Hour).Unix()
	for _, tc := range []struct{ name, header string }{
		{"missing", ""},
		{"mixed", signedHeader(t, jwt.SigningMethodHS256, jwt.MapClaims{"user_id": 7, "device_id": "dev", "exp": future})},
		{"missing exp", signedHeader(t, jwt.SigningMethodHS256, jwt.MapClaims{"user_id": 7})},
		{"expired", signedHeader(t, jwt.SigningMethodHS256, jwt.MapClaims{"user_id": 7, "exp": 1})},
		{"wrong algorithm", signedHeader(t, jwt.SigningMethodHS384, jwt.MapClaims{"user_id": 7, "exp": future})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &fakeStateGetter{}
			r := gin.New()
			r.Use(EnforceState(db, testJWTSecret))
			ok := func(c *gin.Context) { c.Status(http.StatusOK) }
			r.GET("/public", ok)
			r.GET("/user", Middleware(testJWTSecret), ok)
			r.GET("/call", CallMiddleware(testJWTSecret), ok)
			for path, want := range map[string]int{"/public": 200, "/user": 401, "/call": 401} {
				req := httptest.NewRequest("GET", path, nil)
				if tc.header != "" {
					req.Header.Set("Authorization", tc.header)
				}
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				if w.Code != want {
					t.Errorf("%s HTTP %d want %d", path, w.Code, want)
				}
			}
			if db.calls != 0 {
				t.Errorf("unexpected state queries: %d", db.calls)
			}
		})
	}
}

type stubRevocations struct {
	disabled         bool
	err              error
	calls            int
	userID, issuedAt int64
}

func (s *stubRevocations) Revoked(_ context.Context, id, issuedAt int64) (bool, error) {
	s.calls++
	s.userID, s.issuedAt = id, issuedAt
	return s.disabled || issuedAt <= 100, s.err
}

func TestSessionChecksBeforeActivity(t *testing.T) {
	for _, tc := range []struct {
		name            string
		issuedAt        int64
		stale, disabled bool
		redisErr        error
		wantStatus      int
	}{
		{"stale revision", 101, true, false, nil, 401},
		{"Redis error", 101, false, false, errors.New("unavailable"), 401},
		{"disabled", 101, false, true, nil, 401},
		{"before cutoff", 99, false, false, nil, 401},
		{"at cutoff", 100, false, false, nil, 401},
		{"after cutoff", 101, false, false, nil, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &fakeStateGetter{state: accountState{Status: 1, AuthRevision: 1}}
			if tc.stale {
				db.state.AuthRevision++
			}
			rev := &stubRevocations{disabled: tc.disabled, err: tc.redisErr}
			active := 0
			r := gin.New()
			auth := Session(testJWTSecret, db, rev, func(id int64) {
				if id != 7 || db.calls != 1 || rev.calls != 1 {
					t.Error("activity recorded before state checks or for wrong user")
				}
				active++
			})
			r.GET("/", auth, func(c *gin.Context) {
				if UserID(c) != 7 || active != 1 {
					t.Error("session missing user or activity")
				}
				c.Status(200)
			})
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Authorization", signedHeader(t, jwt.SigningMethodHS256, jwt.MapClaims{"user_id": 7, "iat": tc.issuedAt, "exp": time.Now().Add(time.Hour).Unix()}))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.wantStatus || db.calls != 1 {
				t.Fatalf("HTTP %d, state queries %d", w.Code, db.calls)
			}
			if tc.stale && rev.calls != 0 {
				t.Error("stale token reached Redis")
			}
			if !tc.stale && (rev.calls != 1 || rev.userID != 7 || rev.issuedAt != tc.issuedAt) {
				t.Error("unexpected revocation lookup")
			}
			if tc.wantStatus == 401 && active != 0 {
				t.Error("denied request recorded activity")
			}
		})
	}
}

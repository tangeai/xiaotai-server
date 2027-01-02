package userauth

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestParse(t *testing.T) {
	now := time.Now().Unix()
	future := now + 3600
	const exact int64 = 9007199254740993
	for _, tc := range []struct {
		name   string
		values jwt.MapClaims
		want   Claims
	}{
		{"legacy", jwt.MapClaims{"user_id": 42, "exp": future}, Claims{UserID: 42, AuthRevision: 1}},
		{"exact", jwt.MapClaims{"user_id": exact, "auth_revision": exact, "iat": now, "exp": future}, Claims{exact, exact, now}},
		{"max", jwt.MapClaims{"user_id": int64(math.MaxInt64), "exp": future}, Claims{UserID: math.MaxInt64, AuthRevision: 1}},
		{"missing exp", jwt.MapClaims{"user_id": 1}, Claims{}},
		{"expired", jwt.MapClaims{"user_id": 1, "exp": now - 1}, Claims{}},
		{"mixed", jwt.MapClaims{"user_id": 1, "device_id": "dev", "exp": future}, Claims{}},
		{"null device", jwt.MapClaims{"user_id": 1, "device_id": nil, "exp": future}, Claims{}},
		{"device", jwt.MapClaims{"device_id": "dev", "exp": future}, Claims{}},
		{"invalid iat", jwt.MapClaims{"user_id": 1, "iat": "1", "exp": future}, Claims{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, tc.values).SignedString([]byte(testJWTSecret))
			if err != nil {
				t.Fatal(err)
			}
			got, err := Parse(raw, testJWTSecret)
			if got != tc.want || (tc.want.UserID == 0 && !errors.Is(err, ErrUnauthorized)) || (tc.want.UserID != 0 && err != nil) {
				t.Fatalf("got %+v err=%v want %+v", got, err, tc.want)
			}
		})
	}
	for _, claim := range []string{"user_id", "auth_revision"} {
		for _, n := range []any{nil, false, "1", 0, -1, 1.5, json.Number("1.00000000000000001"), json.Number("9007199254740992.5"), json.Number("9223372036854775808")} {
			values := jwt.MapClaims{"user_id": 1, "exp": future}
			values[claim] = n
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, values).SignedString([]byte(testJWTSecret))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = Parse(raw, testJWTSecret); err == nil {
				t.Errorf("accepted %s=%v", claim, n)
			}
		}
	}
	for _, tc := range []struct {
		method jwt.SigningMethod
		key    any
	}{
		{jwt.SigningMethodHS256, []byte("other")},
		{jwt.SigningMethodHS384, []byte(testJWTSecret)},
		{jwt.SigningMethodHS512, []byte(testJWTSecret)},
		{jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType},
	} {
		raw, err := jwt.NewWithClaims(tc.method, jwt.MapClaims{"user_id": 1, "exp": future}).SignedString(tc.key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Parse(raw, testJWTSecret); err == nil {
			t.Errorf("accepted invalid signature with %s", tc.method.Alg())
		}
	}
}

func TestUserEmptySecret(t *testing.T) {
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"user_id": 1, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(raw, ""); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("expected rejection for empty secret")
	}
}

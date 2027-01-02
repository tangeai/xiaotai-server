package deviceauth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestDeviceJWT(t *testing.T) {
	const secret = "device-fixture"
	future := time.Now().Add(time.Hour).Unix()
	for _, tc := range []struct {
		name         string
		id           any
		formal, temp bool
	}{
		{"formal", "dev", true, false},
		{"temporary", "tmp_12345678", false, true},
		{"empty temporary suffix", "tmp_", false, false},
		{"short temporary suffix", "tmp_x", false, true},
		{"64 bytes", strings.Repeat("é", 32), true, false},
		{"65 bytes", strings.Repeat("é", 32) + "x", false, false},
		{"long temporary", "tmp_" + strings.Repeat("x", 61), false, false},
		{"empty", "", false, false},
		{"null", nil, false, false},
		{"number", 42, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"device_id": tc.id, "exp": future}).SignedString([]byte(secret))
			if err != nil {
				t.Fatal(err)
			}
			check := func(id string, err error, valid bool) {
				t.Helper()
				if valid && (err != nil || id != tc.id) || !valid && (id != "" || !errors.Is(err, ErrUnauthorized)) {
					t.Fatalf("id=%q err=%v want valid=%v", id, err, valid)
				}
			}
			id, err := ParseFormal(raw, secret)
			check(id, err, tc.formal)
			id, err = ParseTemp(raw, secret)
			check(id, err, tc.temp)
		})
	}
	for _, tc := range []struct {
		name   string
		method jwt.SigningMethod
		key    any
		exp    any
	}{
		{"missing exp", jwt.SigningMethodHS256, []byte(secret), nil},
		{"expired", jwt.SigningMethodHS256, []byte(secret), time.Now().Add(-time.Hour).Unix()},
		{"wrong key", jwt.SigningMethodHS256, []byte("other"), future},
		{"HS384", jwt.SigningMethodHS384, []byte(secret), future},
		{"HS512", jwt.SigningMethodHS512, []byte(secret), future},
		{"none", jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, future},
		{"mixed", jwt.SigningMethodHS256, []byte(secret), future},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, id := range []string{"dev", "tmp_12345678"} {
				values := jwt.MapClaims{"device_id": id}
				if tc.exp != nil {
					values["exp"] = tc.exp
				}
				if tc.name == "mixed" {
					values["user_id"] = nil
				}
				raw, err := jwt.NewWithClaims(tc.method, values).SignedString(tc.key)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ParseFormal(raw, secret); err == nil {
					t.Fatal("accepted as formal")
				}
				if _, err := ParseTemp(raw, secret); err == nil {
					t.Fatal("accepted as temporary")
				}
			}
		})
	}
}

func TestDeviceEmptySecret(t *testing.T) {
	for _, id := range []string{"dev", "tmp_12345678"} {
		raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"device_id": id, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte{})
		if err != nil {
			t.Fatal(err)
		}
		for _, parse := range []func(string, string) (string, error){ParseFormal, ParseTemp} {
			if _, err := parse(raw, ""); !errors.Is(err, ErrUnauthorized) {
				t.Errorf("accepted empty secret for %q", id)
			}
		}
	}
}

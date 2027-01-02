package bearer

import (
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func TestRequestVerificationScope(t *testing.T) {
	const secret = "test-key"
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"user_id": 1, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Request.Header.Set("Authorization", "Bearer "+raw)
	first := Request(c, secret)
	if first == nil || reflect.ValueOf(first).Pointer() != reflect.ValueOf(Request(c, secret)).Pointer() {
		t.Fatal("expected one verified claim set per request")
	}
	if Request(c, "other") != nil {
		t.Fatal("reused verification across keys")
	}
	if Request(c, secret) == nil {
		t.Fatal("failed verification leaked across keys")
	}
	c.Request.Header.Set("Authorization", "Bearer invalid")
	if Request(c, secret) != nil {
		t.Fatal("reused verification for another token")
	}
}

func TestBearerHeader(t *testing.T) {
	const secret = "test-key"
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"user_id": 1, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, header, want string }{
		{"missing", "", ""},
		{"bare JWT", raw, ""},
		{"Token", "Token " + raw, ""},
		{"Basic", "Basic " + raw, ""},
		{"lowercase", "bearer " + raw, ""},
		{"no space", "Bearer" + raw, ""},
		{"empty", "Bearer ", ""},
		{"valid", "Bearer " + raw, raw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/", nil)
			c.Request.Header.Set("Authorization", tc.header)
			if Token(c) != tc.want {
				t.Error("unexpected token extraction")
			}
			if (Request(c, secret) != nil) != (tc.want != "") {
				t.Error("unexpected verification result")
			}
		})
	}
}

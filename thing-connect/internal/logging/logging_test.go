package logging

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRedactJSONRecursivelyRemovesCredentials(t *testing.T) {
	raw := `{"email":"admin@example.com","password":"PLAIN_CREDENTIAL_VALUE","nested":{"access_token":"JWT_CREDENTIAL_VALUE","device_key":"DEVICE_CREDENTIAL_VALUE"},"items":[{"current_mfa_code":"123456"}]}`
	redacted := RedactJSON(raw)
	for _, secret := range []string{"PLAIN_CREDENTIAL_VALUE", "JWT_CREDENTIAL_VALUE", "DEVICE_CREDENTIAL_VALUE", "123456"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("credential %q remained in %s", secret, redacted)
		}
	}
	if !strings.Contains(redacted, "admin@example.com") || strings.Count(redacted, "[REDACTED]") != 4 {
		t.Fatalf("unexpected redacted JSON: %s", redacted)
	}
}

func TestBodyLogPreservesBodiesLargerThanLogLimit(t *testing.T) {
	previous := slog.Default()
	slog.SetDefault(newLoggerWith(io.Discard, "debug", "text"))
	defer slog.SetDefault(previous)
	gin.SetMode(gin.TestMode)
	payload := `{"value":"` + strings.Repeat("x", maxBodyBytes*2) + `"}`
	router := gin.New()
	router.Use(BodyLog())
	router.POST("/body", func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil || string(body) != payload {
			c.Status(http.StatusBadRequest)
			return
		}
		c.JSON(http.StatusOK, gin.H{"received": len(body)})
	})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("handler received a truncated body: HTTP %d", recorder.Code)
	}
}

func TestBodyForLogSuppressesSensitiveRoutesAndInvalidJSON(t *testing.T) {
	if got := bodyForLog("/v1/user/device/watch", `{"device_id":"fixture","token":"fixture"}`); got != "[REDACTED]" {
		t.Fatal("watch body was not suppressed")
	}
	if got := bodyForLog("/v1/admin/auth/login", `{"email":"a","password":"b"}`); got != "[REDACTED]" {
		t.Fatalf("login body was not suppressed: %s", got)
	}
	if got := bodyForLog("/v1/admin/configs/user-server/smtp", `{"value":{}}`); got != "[REDACTED]" {
		t.Fatalf("config body was not suppressed: %s", got)
	}
	if got := RedactJSON(`not-json-secret`); got != "[UNAVAILABLE]" {
		t.Fatalf("invalid JSON leaked: %s", got)
	}
}

func TestBodyLogSkipsWeChatCallbackAndSharedCallTicket(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(newLoggerWith(&logs, "debug", "json"))
	defer slog.SetDefault(previous)
	router := gin.New()
	router.Use(BodyLog())
	const body = `{"Payload":"private-callback-content"}`
	for _, path := range []string{"/v1/voip/notification/fixture-app", "/v1/voip/user/shared-call-ticket"} {
		router.POST(path, func(c *gin.Context) {
			got, err := io.ReadAll(c.Request.Body)
			if err != nil || string(got) != body {
				t.Fatalf("unexpected request body: %q, %v", got, err)
			}
			c.JSON(http.StatusOK, gin.H{"call_id": "private-ticket"})
		})
		request := httptest.NewRequest(http.MethodPost, path+"?openid=private-identity", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusOK || logs.Len() != 0 {
			t.Fatalf("sensitive route status=%d logs=%s", response.Code, &logs)
		}
	}
}

func TestMaskHeaderHandlesShortBearerAndMAC(t *testing.T) {
	if got := maskHeader("Authorization", "Bearer x"); got != "Bearer ***" {
		t.Fatalf("short bearer mask: %q", got)
	}
	if got := maskHeader("X-MAC", "sensitive-signature"); strings.Contains(got, "sensitive") {
		t.Fatalf("MAC header was not masked: %q", got)
	}
}

func TestConversationBodiesAreNotLogged(t *testing.T) {
	for _, path := range []string{"/v1/ai/device/device/conversations", "/v1/ai/device/device/conversations/record"} {
		if got := bodyForLog(path, `{"data":{"items":[{"content":"private conversation","reference":"signed receipt"}]}}`); got != "[REDACTED]" {
			t.Fatalf("conversation leaked: %s", got)
		}
	}
}

func TestRoleFileDocumentsAndCredentialsAreNotLogged(t *testing.T) {
	for _, path := range []string{"/v1/ai/roles/import", "/v1/ai/roles/role-id/export", "/v1/ai/roles/role-id/import"} {
		payload := `{"document":"private role prompt","credentials":{"/service_config/config/api_key":"service credential"}}`
		if got := bodyForLog(path, payload); got != "[REDACTED]" {
			t.Fatal(path, got)
		}
	}
}

func TestOTADownloadURLsAreOmittedFromBodyLogs(t *testing.T) {
	for _, path := range []string{"/v1/device/ota/check", "/v1/admin/ota/releases", "/admin/v1/ota/files"} {
		if got := bodyForLog(path, `{"url":"https://cdn.example.test/ota?signature=private"}`); got != "[REDACTED]" {
			t.Fatal(path, got)
		}
	}
}

func TestSendCodeLogPrivacy(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	defer slog.SetDefault(prev)
	slog.SetDefault(newLoggerWith(&logs, "debug", "json"))
	r := gin.New()
	if err := r.SetTrustedProxies([]string{"192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	r.Use(BodyLog())
	for _, path := range []string{"/v1/user/send-code", "/v1/user/password-reset/send-code", "/v1/user/phone/send-code", "/v1/user/phone/password-reset/send-code"} {
		logs.Reset()
		r.POST(path, func(c *gin.Context) { c.JSON(200, gin.H{"code": 200}) })
		req := httptest.NewRequest("POST", path+"?email=private", strings.NewReader(`{"email":"private@example.test","phone":"19900000000","captcha":"proof"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "198.51.100.42")
		req.Header.Set("Authorization", "Bearer abcdefghprivate")
		r.ServeHTTP(httptest.NewRecorder(), req)
		out := logs.String()
		if !strings.Contains(out, `"client_ip":"198.51.100.42"`) || strings.Contains(out, "private") || strings.Contains(out, "proof") || strings.Contains(out, "19900000000") {
			t.Fatal("missing client IP or exposed send details", path)
		}
	}
}

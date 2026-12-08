package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/captcha"
	"thing-connect/internal/mailer"
	"thing-connect/internal/service"
)

type failingCaptcha struct{ err error }

func (f failingCaptcha) Verify(context.Context, captcha.CaptchaToken) error {
	return f.err
}

func TestSendCodeDistinguishesCaptchaRejectionFromProviderFailure(t *testing.T) {
	service.RegisterErrors()
	const providerDetail = "private provider error"
	for _, tc := range []struct {
		name    string
		err     error
		status  int
		code    int
		message string
	}{
		{"rejected", captcha.ErrVerifyFailed, http.StatusBadRequest, apiresp.CodeCaptchaFailed, service.ErrCaptchaFailed.Error()},
		{"unavailable", errors.New(providerDetail), http.StatusServiceUnavailable, 503, service.ErrCaptchaUnavailable.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users := service.NewUserService(nil, nil, failingCaptcha{tc.err}, mailer.DisabledMailer{}, "test-only", service.DefaultServiceConfig())
			router := gin.New()
			router.POST("/v1/user/send-code", (&Server{userSvc: users}).postSendCode)
			request := httptest.NewRequest(http.MethodPost, "/v1/user/send-code", strings.NewReader(`{"email":"person@example.test"}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			var body struct {
				Code int    `json:"code"`
				Msg  string `json:"msg"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if response.Code != tc.status || body.Code != tc.code || body.Msg != tc.message || strings.Contains(response.Body.String(), providerDetail) {
				t.Fatalf("unexpected response: HTTP %d %s", response.Code, response.Body)
			}
		})
	}
}

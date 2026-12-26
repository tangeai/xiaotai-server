package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/captcha"
	"thing-connect/internal/config"
	"thing-connect/internal/dynamicconfig"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/sendlimit"
	"thing-connect/internal/service"
	"thing-connect/user-server/handler"
)

type policyCapture struct {
	service.UserCache
	policy sendlimit.Policy
}

func (c *policyCapture) ReserveEmailSend(_ context.Context, _, _ string, p sendlimit.Policy) (time.Duration, error) {
	c.policy = p
	return time.Second, nil
}

type passCaptcha struct{}

func (passCaptcha) Verify(context.Context, captcha.CaptchaToken) error { return nil }

func TestSendConfigUnavailableAndRecovery(t *testing.T) {
	var unavailable atomic.Bool
	unavailable.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if unavailable.Load() {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte(`{"code":200,"data":{"revision":3,"value":{"enabled":true,"provider":"geetest","captcha_id":" fixture ","public_config":{}},"secrets":{"secret_key":"fixture"}}}`))
	}))
	defer srv.Close()
	client, err := dynamicconfig.New(srv.URL, strings.Repeat("x", 32), nil)
	if err != nil {
		t.Fatal(err)
	}
	capture := &policyCapture{}
	users := service.NewUserService(nil, capture, nil, nil, "", service.DefaultServiceConfig())
	phone := &service.PhoneAuth{}
	defer disableCaptcha(users, phone)
	_, refs, err := userDynamicConfig(client, config.TirtcCfg{}, users, nil, phone)
	if err != nil {
		t.Fatal(err)
	}
	var human, limit dynamicconfig.Ref
	for _, r := range refs {
		switch r.Key {
		case "captcha":
			human = r
		case "email.send_rate_limit":
			limit = r
		}
	}
	ctx := context.Background()
	router := gin.New()
	handler.NewServer(users, &service.BindService{}, nil, redisview.DeviceList{}, func(*gin.Context) {}, nil).Register(router)
	check := func(want error) {
		t.Helper()
		if errors.Is(want, service.ErrCaptchaFailed) {
			if _, _, err := users.Login(ctx, "test@example.test", "fixture-password", captcha.CaptchaToken{}); !errors.Is(err, want) {
				t.Fatalf("login after recovery: %v", err)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/config/captcha", nil))
			var response struct {
				Data struct {
					Enabled   bool
					Provider  string
					CaptchaID string            `json:"captcha_id"`
					Public    map[string]string `json:"public_config"`
				}
			}
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &response) != nil || !response.Data.Enabled || response.Data.Provider != "geetest" || response.Data.CaptchaID != "fixture" || response.Data.Public["captcha_id"] != "fixture" {
				t.Fatal("published captcha configuration did not recover")
			}
		}
		for _, fn := range []func(context.Context, string, string, captcha.CaptchaToken) error{users.SendCode, users.SendPasswordResetCode} {
			if err := fn(ctx, "test@example.test", "192.0.2.1", captcha.CaptchaToken{}); !errors.Is(err, want) {
				t.Fatalf("got %v want %v", err, want)
			}
		}
	}
	check(service.ErrCaptchaUnavailable)
	load := func(fail bool) {
		unavailable.Store(fail)
		if err := client.ApplyInitial(ctx, []dynamicconfig.Ref{human}); err != nil {
			t.Fatal(err)
		}
		if fail {
			check(service.ErrCaptchaUnavailable)
		} else {
			check(service.ErrCaptchaFailed)
		}
	}
	load(true)
	load(false)
	load(true)
	load(false)
	for _, raw := range []string{`{"enabled":false}`, `{"enabled":true,"provider":"yidun","captcha_id":"fixture"}`, `{`} {
		_ = human.Apply(dynamicconfig.Snapshot{Value: json.RawMessage(raw)})
		check(service.ErrCaptchaUnavailable)
		if err := human.Apply(dynamicconfig.Snapshot{Value: json.RawMessage(`{"enabled":true,"provider":"geetest","captcha_id":" fixture ","public_config":{}}`), Secrets: json.RawMessage(`{"secret_key":"fixture"}`)}); err != nil {
			t.Fatal(err)
		}
		check(service.ErrCaptchaFailed)
	}
	users.UpdateCaptcha(passCaptcha{})
	for _, tc := range []struct {
		extra string
		day   int
		valid bool
	}{{"", 2000, true}, {`,"max_per_day":77`, 77, true}, {`,"max_per_day":0`, 77, false}} {
		err := limit.Apply(dynamicconfig.Snapshot{Value: json.RawMessage(`{"window":"1h","max_per_email":3,"max_per_ip":8` + tc.extra + "}")})
		if (err == nil) != tc.valid {
			t.Fatal(err)
		}
		check(service.ErrRateLimit)
		if capture.policy.IPDay != 200 || capture.policy.Day != tc.day || capture.policy.Cooldown != time.Minute || capture.policy.Target != 3 {
			t.Fatal(capture.policy)
		}
	}
}

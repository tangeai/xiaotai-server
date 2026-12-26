package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"thing-connect/internal/captcha"
	"thing-connect/internal/config"
	"thing-connect/internal/dynamicconfig"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/service"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/user-server/handler"
)

type fixtureProof struct{}

func (fixtureProof) Verify(_ context.Context, token captcha.CaptchaToken) error {
	if token.UserUA != "offline-agent" || token.UserIP != "192.0.2.18" {
		return errors.New("missing client context")
	}
	switch token.Token {
	case "pass":
		return nil
	case "offline":
		return errors.New("private provider detail")
	default:
		return captcha.ErrVerifyFailed
	}
}

type fixtureDelivery struct{ sent, queued int }

func (d *fixtureDelivery) Send(context.Context, string, string, string) error { d.sent++; return nil }
func (d *fixtureDelivery) Enqueue(context.Context, string) error              { d.queued++; return nil }

func TestEmailCaptchaHTTPStates(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	r := testenv.OpenSendRedisOrSkip(t, cfg)
	defer r.Close()
	accounts := mysql.NewUserStore(db)
	email := uuid.NewString() + "@example.test"
	hash, err := bcrypt.GenerateFromPassword([]byte("fixture-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	id, err := accounts.CreateUser(context.Background(), email, string(hash), 1, "192.0.2.18")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM users WHERE id=?", id)
	delivery := &fixtureDelivery{}
	users := service.NewUserService(accounts, mysql.NewCacheStore(r), nil, delivery, cfg.JWTSecret, service.DefaultServiceConfig())
	users.SetPasswordResetEmailQueue(delivery)
	phone := &service.PhoneAuth{}
	defer disableCaptcha(users, phone)
	var mode atomic.Value
	mode.Store("outage")
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/barrier") {
			_, _ = w.Write([]byte(`{"code":200,"data":{"value":{}}}`))
			return
		}
		switch mode.Load() {
		case "outage":
			w.WriteHeader(503)
		case "enabled":
			_, _ = w.Write([]byte(`{"code":200,"data":{"revision":7,"value":{"enabled":true,"provider":"geetest","captcha_id":"web"},"secrets":{"secret_key":"fixture"}}}`))
		case "disconnect":
			panic(http.ErrAbortHandler)
		case "timeout":
			<-req.Context().Done()
		case "invalid":
			_, _ = w.Write([]byte(`{"code":200,"data":{"revision":7,"value":{"enabled":true}}}`))
		case "disabled":
			_, _ = w.Write([]byte(`{"code":200,"data":{"revision":7,"value":{"enabled":false}}}`))
		case "not found":
			w.WriteHeader(404)
		case "empty":
			_, _ = w.Write([]byte(`{"code":200,"data":{"revision":7}}`))
		case "malformed":
			_, _ = w.Write([]byte(`{`))
		}
	}))
	defer admin.Close()
	client, err := dynamicconfig.New(admin.URL, strings.Repeat("x", 32), r)
	if err != nil {
		t.Fatal(err)
	}
	_, refs, err := userDynamicConfig(client, config.TirtcCfg{}, users, nil, phone)
	if err != nil {
		t.Fatal(err)
	}
	var human dynamicconfig.Ref
	for _, ref := range refs {
		if ref.Key == "captcha" {
			human = ref
		}
	}
	service.RegisterErrors()
	router := gin.New()
	handler.NewServer(users, &service.BindService{}, nil, redisview.DeviceList{Client: r}, func(*gin.Context) {}, nil).Register(router)
	check := func(name, proof string, login, send int) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			before := *delivery
			for _, path := range []string{"login", "send-code", "password-reset/send-code"} {
				target, want := email, login
				if path != "login" {
					target, want = uuid.NewString()+"@example.test", send
				}
				raw := fmt.Sprintf(`{"email":%q,"password":"fixture-password","captcha":{"token":%q}}`, target, proof)
				req := httptest.NewRequest("POST", "/v1/user/"+path, strings.NewReader(raw))
				req.RemoteAddr = "192.0.2.18:8080"
				req.Header.Set("User-Agent", "offline-agent")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				var body struct {
					Code int `json:"code"`
				}
				code := want
				if want == 400 {
					code = 40012
				}
				if json.Unmarshal(w.Body.Bytes(), &body) != nil || w.Code != want || body.Code != code || strings.Contains(w.Body.String(), "private provider detail") {
					t.Errorf("%s got HTTP %d code %d want %d/%d", path, w.Code, body.Code, want, code)
				}
			}
			if send == 200 {
				before.sent++
				before.queued++
			}
			if before != *delivery {
				t.Fatal("unexpected delivery count")
			}
		})
	}
	apply := human.Apply
	captchaRefs := []dynamicconfig.Ref{human}
	if err := client.ApplyInitial(context.Background(), captchaRefs); err != nil {
		t.Fatal(err)
	}
	check("startup unavailable", "", 503, 503)
	poll := func(state string, name string, login, send int) {
		t.Helper()
		mode.Store(state)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		client.Poll(ctx, captchaRefs)
		check(name, "bad", login, send)
		revision, ok := client.Revisions()["user-server/captcha"]
		if (login == 503 && ok) || (login != 503 && (!ok || revision != 7)) {
			t.Fatalf("%s: unexpected applied revision %d (%t)", name, revision, ok)
		}
	}
	poll("outage", "poll without verifier", 503, 503)
	poll("enabled", "published", 400, 400)
	poll("outage", "enabled then 503", 400, 400)
	poll("disconnect", "enabled then disconnect", 400, 400)
	poll("timeout", "enabled then timeout", 400, 400)
	poll("invalid", "invalid same revision", 503, 503)
	poll("outage", "no resurrection", 503, 503)
	poll("enabled", "same revision recovery", 400, 400)
	poll("disabled", "published opt out", 200, 503)
	poll("outage", "opt out then 503", 503, 503)
	for _, state := range []string{"not found", "empty", "malformed"} {
		poll("enabled", "republished", 400, 400)
		poll(state, "missing or malformed", 503, 503)
	}
	poll("enabled", "final recovery", 400, 400)
	// A second notification confirms that the preceding refresh finished.
	func() {
		ns := "fixture-" + uuid.NewString()
		sub := human
		sub.Namespace = ns
		ack := make(chan struct{}, 1)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		done := make(chan struct{})
		barrier := dynamicconfig.Ref{Namespace: ns, Key: "barrier", OnUnavailable: func() {}, Apply: func(dynamicconfig.Snapshot) error {
			select {
			case ack <- struct{}{}:
			case <-ctx.Done():
			}
			return nil
		}}
		go func() { defer close(done); client.Run(ctx, []dynamicconfig.Ref{sub, barrier}) }()
		defer func() { cancel(); <-done }()
		wait := func() {
			t.Helper()
			select {
			case <-ack:
			case <-ctx.Done():
				t.Fatal("missing refresh acknowledgement")
			}
		}
		wait()
		publish := func(key string) {
			t.Helper()
			raw := fmt.Sprintf(`{"namespace":%q,"config_key":%q}`, ns, key)
			for {
				n, err := r.Publish(ctx, "thingconnect:admin:config-events", raw).Result()
				if err != nil {
					t.Fatal(err)
				}
				if n > 0 {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		for _, tc := range []struct {
			state       string
			login, send int
		}{
			{"outage", 400, 400},
			{"disconnect", 400, 400},
			{"timeout", 400, 400},
			{"invalid", 503, 503},
			{"outage", 503, 503},
			{"enabled", 400, 400},
			{"not found", 503, 503},
			{"enabled", 400, 400},
			{"empty", 503, 503},
			{"disabled", 200, 503},
			{"outage", 503, 503},
			{"enabled", 400, 400},
		} {
			mode.Store(tc.state)
			publish("captcha")
			publish("barrier")
			wait()
			check("notification "+tc.state, "", tc.login, tc.send)
		}
	}()
	if err := apply(dynamicconfig.Snapshot{Value: json.RawMessage(`{"enabled":false}`)}); err != nil {
		t.Fatal(err)
	}
	check("explicitly disabled", "", 200, 503)
	for i, raw := range []string{"{}", "null", `{"enabled":null}`, `{"enabled":true,"provider":"geetest","captcha_id":"fixture"}`, "{"} {
		if err := apply(dynamicconfig.Snapshot{Value: json.RawMessage(raw)}); err == nil {
			t.Fatal("invalid snapshot accepted")
		}
		check(fmt.Sprintf("invalid %d", i), "", 503, 503)
	}
	users.UpdateCaptcha(fixtureProof{})
	check("enabled rejected", "bad", 400, 400)
	check("enabled success", "pass", 200, 200)
	check("provider outage", "offline", 503, 503)
	if err := apply(dynamicconfig.Snapshot{}); err == nil {
		t.Fatal("missing snapshot accepted")
	}
	check("lost snapshot", "pass", 503, 503)
	users.UpdateCaptcha(fixtureProof{})
	check("recovered", "pass", 200, 200)
}

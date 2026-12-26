package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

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
	_, refs, err := userDynamicConfig(&dynamicconfig.Client{}, config.TirtcCfg{}, users, nil, phone)
	if err != nil {
		t.Fatal(err)
	}
	var apply func(dynamicconfig.Snapshot) error
	for _, ref := range refs {
		if ref.Key == "captcha" {
			apply = ref.Apply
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
	check("startup unavailable", "", 503, 503)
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

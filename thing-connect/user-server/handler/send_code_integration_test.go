package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"thing-connect/internal/cache"
	"thing-connect/internal/captcha"
	"thing-connect/internal/logging"
	"thing-connect/internal/service"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

type sendMailRecorder struct{ sent chan string }

func (m sendMailRecorder) Send(_ context.Context, to, _, _ string) error {
	if strings.HasPrefix(to, "error") {
		return errors.New("smtp private-ticket " + to)
	}
	m.sent <- to
	return nil
}

func TestPublicEmailAdmissionAndResetPrivacy(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	r := testenv.OpenSendRedisOrSkip(t, cfg)
	ctx := context.Background()
	defer r.Close()
	var logs bytes.Buffer
	previous := slog.Default()
	defer slog.SetDefault(previous)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	suffix := uuid.NewString() + "@example.test"
	active, disabled, missing := "active"+suffix, "disabled"+suffix, "missing"+suffix
	store := mysql.NewUserStore(db)
	for _, email := range []string{active, disabled} {
		id, err := store.CreateUser(ctx, email, "fixture", 1, "192.0.2.1")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Exec("DELETE FROM users WHERE id=?", id)
		if email == disabled {
			if _, err := db.Exec("UPDATE users SET status=0 WHERE id=?", id); err != nil {
				t.Fatal(err)
			}
		}
	}
	mail := sendMailRecorder{make(chan string, 8)}
	codes := mysql.NewCacheStore(r)
	users := service.NewUserService(store, codes, nil, mail, "", service.DefaultServiceConfig())
	done := make(chan error, 4)
	queue, err := service.NewInMemoryPasswordResetEmailQueue(func(ctx context.Context, email string) error {
		err := users.DeliverPasswordResetCode(ctx, email)
		done <- err
		return err
	}, cache.NewPasswordResetMailGate(r))
	if err != nil {
		t.Fatal(err)
	}
	users.SetPasswordResetEmailQueue(queue)
	workers, stop := context.WithCancel(ctx)
	defer stop()
	finished := make(chan struct{})
	go func() { defer close(finished); queue.Run(workers) }()
	service.RegisterErrors()
	router := gin.New()
	router.Use(logging.RequestID("user"))
	server := Server{userSvc: users}
	const register = "/v1/user/send-code"
	const reset = "/v1/user/password-reset/send-code"
	router.POST(register, server.postSendCode)
	router.POST(reset, server.postPasswordResetSendCode)
	post := func(path, email string, status int) string {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(fmt.Sprintf(`{"email":%q,"validate":"private-ticket"}`, email)))
		req.RemoteAddr = "[2001:db8:" + suffix[:4] + "::1]:443"
		req.Header.Set("X-Request-ID", "send-fixture")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status || status == 200 && !strings.Contains(w.Body.String(), `"msg":"ok"`) {
			t.Fatalf("want %d got %d", status, w.Code)
		}
		return w.Header().Get("Retry-After")
	}
	post(register, active, 503)
	post(reset, active, 503)
	users.UpdateCaptcha(failingCaptcha{})
	for _, ip := range []string{"", "bad-ip"} {
		if !errors.Is(users.SendCode(ctx, active, ip, captcha.CaptchaToken{}), service.ErrRateLimit) {
			t.Fatal("invalid ip admitted")
		}
	}
	alias := "alias" + suffix[:8] + "+tag" + suffix
	post(register, alias, 200)
	if len(mail.sent) != 1 || <-mail.sent != alias {
		t.Fatal("changed delivery identity")
	}
	if code, err := codes.GetEmailCode(ctx, alias); err != nil || code == "" {
		t.Fatal("changed storage identity")
	}
	if retry := post(reset, "alias"+suffix[:8]+"+other"+suffix, 429); retry != "60" {
		t.Fatalf("cooldown %q", retry)
	}
	for _, email := range []string{missing, disabled, active} {
		post(reset, email, 200)
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("worker timeout")
		}
		if email != active {
			if code, err := codes.GetEmailCode(ctx, "password_reset:"+email); err != nil || code != "" {
				t.Fatal("ineligible reset stored")
			}
		}
		if email == active {
			if len(mail.sent) != 1 || <-mail.sent != active {
				t.Fatal("missing reset")
			}
		} else if len(mail.sent) != 0 {
			t.Fatal("ineligible reset sent")
		}
	}
	post(register, "error"+suffix, 500)
	base := "alias" + suffix[:8] + "@example.test"
	const prefix = "password_reset_attempt:email-code:send:"
	if err := r.PExpire(ctx, prefix+"cooldown:email:"+base, 2300*time.Millisecond).Err(); err != nil {
		t.Fatal(err)
	}
	if retry := post(register, base, 429); retry != "3" {
		t.Fatal("incorrect remaining cooldown", retry)
	}

	stop()
	<-finished
	r.Close()
	post(register, "offline"+suffix, 500)
	if len(mail.sent) != 0 {
		t.Fatal("sent without Redis")
	}
	output := logs.String()
	for _, v := range []string{"private-ticket", suffix, "alias+tag", "active" + suffix} {
		if strings.Contains(output, v) {
			t.Fatal("private content logged")
		}
	}
	for _, v := range []string{`"request_id":"send-fixture"`, `"client_ip":"2001:db8:`, `"captcha_provider"`, `"captcha_outcome"`, `"rate_limit_outcome":"rejected"`, `"delivery_outcome":"skipped"`, `"delivery_outcome":"sent"`, `"duration_ms"`} {
		if !strings.Contains(output, v) {
			t.Errorf("missing %s", v)
		}
	}
}

func TestSendCodeRetryAfter(t *testing.T) {
	service.RegisterErrors()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{service.ErrRateLimit, ""},
		{&service.SendLimitError{}, ""},
		{&service.SendLimitError{RetryAfter: -time.Second}, ""},
		{&service.SendLimitError{RetryAfter: time.Second}, "1"},
		{&service.SendLimitError{RetryAfter: time.Second + time.Millisecond}, "2"},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/v1/user/send-code", nil)
		sendCodeError(c, tc.err)
		if w.Code != 429 || w.Header().Get("Retry-After") != tc.want {
			t.Errorf("got %d Retry-After %q, want 429 %q", w.Code, w.Header().Get("Retry-After"), tc.want)
		}
	}
}

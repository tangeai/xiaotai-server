package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"thing-connect/internal/captcha"
	"thing-connect/internal/mailer"
	"thing-connect/internal/service"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestEmailLoginFailureBudgetWithMySQLAndRedis(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	ctx := context.Background()
	const password = "login-fixture-password"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	suffix := uuid.NewString()
	email, unknown := suffix+"@example.test", suffix+"-unknown@example.test"
	// The requests use an expanded hextet to exercise address normalization.
	source := fmt.Sprintf("2001:0db8:%s:%s::1", suffix[:4], suffix[4:8])
	otherSource := fmt.Sprintf("2001:0db8:%s:%s::2", suffix[:4], suffix[4:8])
	sourceKeyIP := netip.MustParseAddr(source).String()
	otherSourceKeyIP := netip.MustParseAddr(otherSource).String()
	accounts := mysql.NewUserStore(db)
	id, err := accounts.CreateUser(ctx, email, string(hash), 1, source)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM users WHERE id=?", id)
	ipKey := "login:email:failures:ip:" + sourceKeyIP
	accountKey := "login:email:failures:account-source:" + fmt.Sprintf("%x", sha256.Sum256([]byte(email+"\x00"+sourceKeyIP)))
	defer rdb.Del(ctx, ipKey, accountKey, "login:email:failures:ip:"+otherSourceKeyIP,
		"login:email:failures:account-source:"+fmt.Sprintf("%x", sha256.Sum256([]byte(unknown+"\x00"+otherSourceKeyIP))))

	s := &Server{userSvc: service.NewUserService(accounts, mysql.NewCacheStore(rdb), captcha.DevVerifier{}, mailer.DisabledMailer{}, cfg.JWTSecret, service.DefaultServiceConfig())}
	service.RegisterErrors()
	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		t.Fatal(err)
	}
	router.POST("/v1/user/login", s.postLogin)
	login := func(address, account, submitted string, status, code int) {
		t.Helper()
		data, err := json.Marshal(map[string]string{"email": account, "password": submitted})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/v1/user/login", strings.NewReader(string(data)))
		req.RemoteAddr = net.JoinHostPort(address, "12345")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var envelope struct{ Code int }
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || rec.Code != status || envelope.Code != code {
			t.Fatalf("login: got HTTP %d, code %d, want HTTP %d, code %d", rec.Code, envelope.Code, status, code)
		}
	}
	for i := 0; i < 41; i++ {
		login(source, email, password, 200, 200)
	}
	for i := 0; i < 10; i++ {
		login(source, email, "incorrect", 401, 4091)
	}
	login(source, email, password, 429, 429)
	login(otherSource, email, password, 200, 200)
	login(otherSource, unknown, password, 401, 4091)

	for _, key := range []string{ipKey, accountKey} {
		if ok, err := rdb.PExpire(ctx, key, time.Millisecond).Result(); err != nil || !ok {
			t.Fatalf("failure window was not active: %v", err)
		}
	}
	deadline := time.Now().Add(time.Second)
	for {
		count, err := rdb.Exists(ctx, ipKey, accountKey).Result()
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("failure window did not expire: %v", err)
		}
		if count == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	login(source, email, password, 200, 200)
	if _, err := db.Exec("UPDATE users SET status=0 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	login(source, email, "incorrect", 401, 4091)
	login(source, email, password, 403, 4093)
}

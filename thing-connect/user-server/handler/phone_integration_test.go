package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/cache"
	"thing-connect/internal/captcha"
	"thing-connect/internal/logging"
	"thing-connect/internal/mailer"
	"thing-connect/internal/sendlimit"
	"thing-connect/internal/service"
	"thing-connect/internal/smslog"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/userauth"
	"thing-connect/user-server/handler"
)

type phoneTestCaptcha struct{}

func (phoneTestCaptcha) Verify(_ context.Context, token captcha.CaptchaToken) error {
	if token.UserIP == "192.0.2.1" && token.UserUA != "fixture-agent" {
		return captcha.ErrVerifyFailed
	}
	if token.Token == "mock-proof" {
		return nil
	}
	return captcha.ErrVerifyFailed
}

type phoneTestMessage struct {
	purpose service.PhoneCodePurpose
	phone   string
	code    string
}

type phoneTestSender struct{ messages chan phoneTestMessage }

func (s phoneTestSender) SendPhoneCode(ctx context.Context, purpose service.PhoneCodePurpose, phone, code string) (smslog.ProviderResult, error) {
	switch phone {
	case "+8619900000125":
		return smslog.ProviderResult{Category: "http", Code: "NoPermission", HTTPStatus: 403},
			&service.PhoneCodeRejection{Reason: "provider_permission_denied"}
	case "+8619900000126":
		return smslog.ProviderResult{}, service.ErrPhoneCodeDelivery
	}
	select {
	case s.messages <- phoneTestMessage{purpose, phone, code}:
		return smslog.ProviderResult{}, nil
	case <-ctx.Done():
		return smslog.ProviderResult{}, ctx.Err()
	}
}

type phoneTestCache struct {
	service.PhoneCodeStore
	published chan struct{}
}

// Notify the fixture only when the code can be consumed. The fixture bypasses
// the resend interval so registration and recovery can run back to back.
func (s phoneTestCache) AllowSend(ctx context.Context, phoneKey, ipKey string, p sendlimit.Policy) (time.Duration, error) {
	p.Cooldown = time.Millisecond
	return s.PhoneCodeStore.AllowSend(ctx, phoneKey, ipKey, p)
}

func (s phoneTestCache) PublishDelivery(ctx context.Context, key, delivery, digest string, attempts int, ttl time.Duration) (bool, error) {
	ok, err := s.PhoneCodeStore.PublishDelivery(ctx, key, delivery, digest, attempts, ttl)
	if ok && err == nil {
		s.published <- struct{}{}
	}
	return ok, err
}

func TestPhoneAuthEndToEndWithFakeSMSAndCaptcha(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	rdb := testenv.OpenSendRedisOrSkip(t, cfg)
	defer rdb.Close()

	const number = "+8619900000123"
	const stagedNumber = "+8619900000124"
	const unregisteredNumber = "+8619900000127"
	const email = "legacy-phone-flow@example.test"
	cleanup := func() {
		_, _ = db.Exec(`DELETE c FROM user_connection c JOIN users u ON u.id=c.user_id WHERE u.phone IN (?,?,?) OR u.email=?`, number, stagedNumber, unregisteredNumber, email)
		_, _ = db.Exec(`DELETE FROM users WHERE phone IN (?,?,?) OR email=?`, number, stagedNumber, unregisteredNumber, email)
		_, _ = db.Exec(`DELETE FROM sms_delivery_log WHERE phone_mask IN ('199****0123','199****0124','199****0125','199****0126','199****0127')`)
	}
	cleanup()
	defer cleanup()
	store := mysql.NewUserStore(db)
	userCache := mysql.NewCacheStore(rdb)
	users := service.NewUserService(store, userCache, testPassVerifier{}, mailer.DisabledMailer{}, cfg.JWTSecret, service.DefaultServiceConfig())
	published := make(chan struct{}, 4)
	codeStore := phoneTestCache{cache.NewPhoneCodeStore(rdb), published}
	codes, err := service.NewPhoneCodes(codeStore, []byte(time.Now().Format(time.RFC3339Nano)+" test-fixture-key"))
	if err != nil {
		t.Fatal(err)
	}
	phone, err := service.NewPhoneAuth(store, users, codes, mysql.NewSMSDeliveryLog(db))
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan struct{})
	go func() { defer close(finished); phone.Run(ctx) }()
	defer func() { cancel(); <-finished }()
	service.RegisterErrors()
	r := gin.New()
	if err := r.SetTrustedProxies(nil); err != nil {
		t.Fatal(err)
	}
	r.Use(logging.RequestID("user"))
	var registered, loggedIn, active []int64
	users.RecordActiveUser = func(id int64) { registered = append(registered, id) }
	users.RecordUserLogin = func(id int64) { loggedIn = append(loggedIn, id) }
	handler.RegisterPhone(r, phone)
	handler.RegisterAccount(r, userauth.Session(cfg.JWTSecret, store, cache.UserRevocations{Client: rdb}, func(id int64) { active = append(active, id) }), service.NewAccountService(mysql.NewAccountReader(db)))
	postWithLanguage := func(locale, path string, body gin.H, status, code int) map[string]any {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/v1/user/phone"+path, bytes.NewReader(raw))
		request.Header.Set("X-Request-ID", "sms-fixture")
		request.Header.Set("User-Agent", "fixture-agent")
		if locale != "" {
			request.Header.Set("Accept-Language", locale)
		}
		r.ServeHTTP(w, request)
		if status == 429 && w.Header().Get("Retry-After") != "3" {
			t.Fatal("invalid SMS Retry-After")
		}
		var response struct {
			Code int            `json:"code"`
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != status || response.Code != code {
			t.Fatalf("%s: HTTP=%d code=%d (want %d/%d), decode error=%v", path, w.Code, response.Code, status, code, err)
		}
		return response.Data
	}
	post := func(path string, body gin.H, status, code int) map[string]any {
		t.Helper()
		return postWithLanguage("", path, body, status, code)
	}
	proof := gin.H{"provider": "yidun", "token": "mock-proof", "metadata": gin.H{"captcha_id": "fixture-web"}}
	miniProof := gin.H{"provider": "yidun", "token": "mock-proof", "metadata": gin.H{"captcha_id": "fixture-mini"}}
	post("/send-code", gin.H{"phone": "+12025550123", "captcha": proof}, 400, apiresp.CodeMainlandPhone)
	post("/send-code", gin.H{"phone": number, "captcha": proof}, 503, 503)
	phone.UpdateCaptcha(phoneTestCaptcha{}, "fixture-web", "fixture-mini")
	sender := phoneTestSender{make(chan phoneTestMessage, 4)}
	phone.UpdateSender(sender)
	post("/send-code", gin.H{"phone": number}, 400, apiresp.CodeCaptchaFailed)
	post("/send-code", gin.H{"phone": "0086 199-0000-0123", "captcha": proof}, 200, 200)
	readMessage := func(target string, purpose service.PhoneCodePurpose) string {
		t.Helper()
		select {
		case <-published:
		case <-time.After(5 * time.Second):
			t.Fatal("fake SMS code was not published")
		}
		message := <-sender.messages
		if message.purpose != purpose || message.phone != target || len(message.code) != 6 {
			t.Fatal("unexpected fake SMS destination, purpose or code shape")
		}
		return message.code
	}
	registration := readMessage(number, service.PhoneRegistration)
	post("/password-reset", gin.H{"phone": number, "code": registration, "password": "test-password"}, 400, apiresp.CodeInvalidCode)
	postWithLanguage("en", "/register", gin.H{"phone": number, "code": registration, "password": "test-password"}, 400, apiresp.CodeEmailRequired)
	account := post("/register", gin.H{"phone": "19900000123", "code": registration, "password": "test-password"}, 200, 200)
	post("/register", gin.H{"phone": number, "code": registration, "password": "test-password"}, 400, apiresp.CodeInvalidCode)
	post("/login", gin.H{"phone": number, "password": "incorrect", "captcha": miniProof}, 401, apiresp.CodeInvalidCreds)
	post("/login", gin.H{"phone": "+8619900000124", "password": "incorrect", "captcha": miniProof}, 401, apiresp.CodeInvalidCreds)
	who := postWithLanguage("en-US", "/login", gin.H{"phone": "8619900000123", "password": "test-password", "captcha": miniProof}, 200, 200)
	if account["user_id"] != who["user_id"] {
		t.Fatal("phone variants resolved different users")
	}
	me := func(token any) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/v1/user/me", nil)
		request.Header.Set("Authorization", "Bearer "+token.(string))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, request)
		return w
	}
	if w := me(who["token"]); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(number)) {
		t.Fatal("profile missing phone")
	}
	post("/password-reset/send-code", gin.H{"phone": number, "captcha": miniProof}, 200, 200)
	reset := readMessage(number, service.PhonePasswordReset)
	post("/password-reset", gin.H{"phone": number, "code": reset, "password": "changed-password"}, 200, 200)
	post("/password-reset", gin.H{"phone": number, "code": reset, "password": "changed-password"}, 400, apiresp.CodeInvalidCode)
	if w := me(who["token"]); w.Code != 401 {
		t.Fatal("session issued before reset was not revoked")
	}
	if len(registered) != 1 || len(loggedIn) != 1 || len(active) != 1 || registered[0] != loggedIn[0] || active[0] != registered[0] {
		t.Fatal("registration, login or authenticated activity counted incorrectly")
	}
	post("/login", gin.H{"phone": number, "password": "test-password", "captcha": miniProof}, 401, apiresp.CodeInvalidCreds)
	post("/login", gin.H{"phone": number, "password": "changed-password", "captcha": miniProof}, 200, 200)
	post("/send-code", gin.H{"phone": number, "captcha": proof}, 200, 200)
	duplicateCode := readMessage(number, service.PhoneRegistration)
	post("/register/verify-code", gin.H{"phone": number, "code": duplicateCode}, 409, apiresp.CodeUserExists)
	post("/password-reset/send-code", gin.H{"phone": unregisteredNumber, "captcha": proof}, 200, 200)
	if _, err := db.Exec(`UPDATE users SET status=0 WHERE phone=?`, number); err != nil {
		t.Fatal(err)
	}
	post("/login", gin.H{"phone": number, "password": "changed-password", "captcha": miniProof}, 403, apiresp.CodeAccountDisabled)
	post("/login", gin.H{"phone": number, "password": "wrong-password", "captcha": miniProof}, 401, apiresp.CodeInvalidCreds)
	post("/password-reset/send-code", gin.H{"phone": number, "captcha": miniProof}, 200, 200)
	post("/send-code", gin.H{"phone": "+8619900000125", "captcha": proof}, 200, 200)
	post("/send-code", gin.H{"phone": "+8619900000126", "captcha": proof}, 200, 200)
	postWithLanguage("en-AU", "/send-code", gin.H{"phone": stagedNumber, "captcha": miniProof}, 400, apiresp.CodeEmailRequired)
	postWithLanguage("zh-CN", "/send-code", gin.H{"phone": stagedNumber, "captcha": miniProof}, 200, 200)
	staged := readMessage(stagedNumber, service.PhoneRegistration)
	postWithLanguage("en-US", "/register/verify-code", gin.H{"phone": stagedNumber, "code": staged}, 400, apiresp.CodeEmailRequired)
	grant := post("/register/verify-code", gin.H{"phone": stagedNumber, "code": staged}, 200, 200)["registration_token"]
	postWithLanguage("en-GB", "/register", gin.H{"phone": stagedNumber, "registration_token": grant, "password": "test-password"}, 400, apiresp.CodeEmailRequired)
	post("/register/verify-code", gin.H{"phone": stagedNumber, "code": staged}, 400, apiresp.CodeInvalidCode)
	post("/register", gin.H{"phone": number, "registration_token": grant, "password": "test-password"}, 400, apiresp.CodeInvalidCode)
	post("/register", gin.H{"phone": stagedNumber, "registration_token": grant, "password": "short"}, 400, 40000)
	post("/register", gin.H{"phone": stagedNumber, "registration_token": grant, "password": "test-password"}, 200, 200)
	post("/register", gin.H{"phone": stagedNumber, "registration_token": grant, "password": "test-password"}, 400, apiresp.CodeInvalidCode)
	if err := userCache.SetEmailCode(ctx, email, "654321", time.Minute); err != nil {
		t.Fatal(err)
	}
	_, legacyID, err := users.Register(ctx, email, "legacy-password", "654321", "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, id, err := users.Login(ctx, email, "legacy-password", captcha.CaptchaToken{UserIP: "192.0.2.1"}); err != nil || id != legacyID {
		t.Fatal("legacy email login failed", err)
	}
	var finalCount int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := db.Get(&finalCount, `SELECT COUNT(*) FROM sms_delivery_log
			WHERE phone_mask IN ('199****0123','199****0124','199****0125','199****0126','199****0127') AND reason<>'processing'`); err != nil {
			t.Fatal(err)
		}
		if finalCount == 8 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(sender.messages) != 0 {
		t.Fatal("unexpected SMS delivery")
	}
	if finalCount != 8 {
		t.Fatalf("found %d completed SMS log rows, want 8", finalCount)
	}
	for _, want := range []struct {
		phone, purpose, status, reason string
		count                          int
	}{
		{"199****0123", "registration", "accepted", "", 2},
		{"199****0123", "password_reset", "accepted", "", 1},
		{"199****0127", "password_reset", "not_sent", "account_ineligible", 1},
		{"199****0123", "password_reset", "not_sent", "account_ineligible", 1},
		{"199****0125", "registration", "rejected", "provider_permission_denied", 1},
		{"199****0126", "registration", "unconfirmed", "submission_unconfirmed", 1},
		{"199****0124", "registration", "accepted", "", 1},
	} {
		var count int
		if err := db.Get(&count, `SELECT COUNT(*) FROM sms_delivery_log
			WHERE phone_mask=? AND purpose=? AND status=? AND reason=?`,
			want.phone, want.purpose, want.status, want.reason); err != nil || count != want.count {
			t.Fatalf("missing SMS status %s for %s: count=%d err=%v", want.status, want.purpose, count, err)
		}
	}
	policy, err := sendlimit.SMS([]byte(sendlimit.SMSDefault))
	if err != nil {
		t.Fatal(err)
	}
	policy.Day = 1
	phone.UpdateSendRateLimit(policy)
	if err := rdb.PExpire(ctx, "phone_code:limit:send:global:day", 2700*time.Millisecond).Err(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/send-code", "/password-reset/send-code"} {
		post(path, gin.H{"phone": "+8619900000128", "captcha": proof}, 429, 429)
	}
	// A valid code issued before deletion or suspension still reports status after proof.
	for _, tc := range []struct {
		number     string
		http, code int
	}{{unregisteredNumber, 404, apiresp.CodeUserNotRegistered}, {number, 403, apiresp.CodeAccountDisabled}} {
		outcome := codes.Deliver(ctx, sender, service.PhonePasswordReset, tc.number)
		if outcome.Status != smslog.Accepted {
			t.Fatal(outcome)
		}
		proofCode := readMessage(tc.number, service.PhonePasswordReset)
		post("/password-reset", gin.H{"phone": tc.number, "code": proofCode, "password": "fixture-password"}, tc.http, tc.code)
	}

	rdb.Close()
	post("/send-code", gin.H{"phone": "+8619900000128", "captcha": proof}, 500, 50000)
	cancel()
	<-finished
	if len(sender.messages) != 0 {
		t.Fatal("delivered while Redis unavailable")
	}
	for _, private := range []string{number[3:], unregisteredNumber[3:], "mock-proof", registration, reset, "fixture-web"} {
		if strings.Contains(logs.String(), private) {
			t.Fatal("sensitive SMS details in logs")
		}
	}
	for _, field := range []string{`"request_id":"sms-fixture"`, `"target":"199****0123"`, `"delivery_outcome":"skipped"`, `"delivery_outcome":"accepted"`, `"captcha_outcome":"rejected"`} {
		if !strings.Contains(logs.String(), field) {
			t.Error("missing " + field)
		}
	}
}

func TestPhoneQueueStopAndMultiInstanceRecovery(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	db2 := testenv.OpenDBOrSkip(t, cfg)
	defer db2.Close()
	rdb := testenv.OpenSendRedisOrSkip(t, cfg)
	defer rdb.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	logStore := mysql.NewSMSDeliveryLog(db)
	codeSecret := []byte("test-isolated-phone-code-key-" + time.Now().String())
	messages := make(chan phoneTestMessage, 128)
	newInstance := func(log service.SMSDeliveryLog) *service.PhoneAuth {
		t.Helper()
		store := mysql.NewUserStore(db)
		users := service.NewUserService(store, mysql.NewCacheStore(rdb), testPassVerifier{}, mailer.DisabledMailer{}, cfg.JWTSecret, service.DefaultServiceConfig())
		codes, err := service.NewPhoneCodes(cache.NewPhoneCodeStore(rdb), codeSecret)
		if err != nil {
			t.Fatal(err)
		}
		auth, err := service.NewPhoneAuth(store, users, codes, log)
		if err != nil {
			t.Fatal(err)
		}
		auth.UpdateCaptcha(phoneTestCaptcha{}, "mock-web", "mock-mini")
		policy, _ := sendlimit.SMS([]byte(sendlimit.SMSDefault))
		policy.Minute, policy.Day = 100000, 100000
		auth.UpdateSendRateLimit(policy)
		auth.UpdateSender(phoneTestSender{messages})
		return auth
	}
	a, b := newInstance(logStore), newInstance(mysql.NewSMSDeliveryLog(db2))
	proof := func(i int) captcha.CaptchaToken {
		return captcha.CaptchaToken{Provider: "yidun", Token: "mock-proof", UserIP: fmt.Sprintf("198.51.100.%d", i), Metadata: map[string]string{"captcha_id": "mock-web"}}
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM sms_delivery_log WHERE phone_mask LIKE '199****7%'"); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM sms_delivery_log WHERE phone_mask LIKE '199****7%'")
	for i := 1; i <= 128; i++ {
		if err := a.RequestCode(ctx, service.PhoneRegistration, fmt.Sprintf("+861990000%04d", 7000+i), proof(i)); err != nil {
			t.Fatal(err)
		}
	}
	const retryNumber = "+8619900007999"
	if err := a.RequestCode(ctx, service.PhoneRegistration, retryNumber, proof(200)); !errors.Is(err, service.ErrRateLimit) {
		t.Fatalf("queue full returned %v", err)
	}
	if err := b.RequestCode(ctx, service.PhoneRegistration, retryNumber, proof(200)); err != nil {
		t.Fatalf("queue full charged shared admission: %v", err)
	}
	if err := a.RequestCode(ctx, service.PhoneRegistration, "+8619900007989", proof(201)); !errors.Is(err, service.ErrRateLimit) {
		t.Fatalf("queue no longer full: %v", err)
	}

	// Stop while tasks are still queued, before any can start submission.
	stopped, stop := context.WithCancel(ctx)
	stop()
	a.Run(stopped)
	var discarded int
	if err := db.GetContext(ctx, &discarded, `SELECT COUNT(*) FROM sms_delivery_log
		WHERE phone_mask LIKE '199****71%' OR phone_mask LIKE '199****70%'`); err != nil || discarded != 128 {
		t.Fatalf("queued records = %d, err=%v", discarded, err)
	}
	if err := db.GetContext(ctx, &discarded, `SELECT COUNT(*) FROM sms_delivery_log
		WHERE phone_mask LIKE '199****7%' AND status='not_sent' AND reason='queue_stopped'`); err != nil || discarded != 128 {
		t.Fatalf("discarded records = %d, err=%v", discarded, err)
	}
	if len(messages) != 0 {
		t.Fatal("stopped worker submitted queued SMS")
	}

	// The legacy shape has no evidence of whether the instance sent. Age the
	// synthetic row to represent a crash, while a second instance has fresh work.
	orphan, err := logStore.Start(ctx, "199****7998", service.PhoneRegistration)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE sms_delivery_log SET requested_at_ms=requested_at_ms-121000 WHERE id=?", orphan); err != nil {
		t.Fatal(err)
	}
	// Both instances may run the same startup reconciliation concurrently.
	recovered := make(chan error, 2)
	for _, s := range []*mysql.SMSDeliveryLog{logStore, mysql.NewSMSDeliveryLog(db2)} {
		go func(adapter *mysql.SMSDeliveryLog) {
			_, err := adapter.Reconcile(ctx)
			recovered <- err
		}(s)
	}
	for i := 0; i < 2; i++ {
		if err := <-recovered; err != nil {
			t.Fatal(err)
		}
	}
	if err := logStore.Finish(ctx, orphan, smslog.Outcome{Status: smslog.Accepted}); err != nil {
		t.Fatal(err)
	}
	var result string
	if err := db.GetContext(ctx, &result, "SELECT CONCAT(status,'/',reason) FROM sms_delivery_log WHERE id=?", orphan); err != nil || result != "unconfirmed/processing_expired" {
		t.Fatalf("orphan result = %q, err=%v", result, err)
	}
	if err := db2.GetContext(ctx, &result, "SELECT CONCAT(status,'/',reason) FROM sms_delivery_log WHERE phone_mask='199****7999'"); err != nil || result != "unconfirmed/processing" {
		t.Fatalf("fresh instance result = %q, err=%v", result, err)
	}
	// A worker on the other instance resumes its own current job only.
	runCtx, stopB := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.Run(runCtx)
	}()
	defer func() { stopB(); <-done }()
	select {
	case message := <-messages:
		if message.phone != retryNumber {
			t.Fatal("recovery replayed an orphan")
		}
	case <-ctx.Done():
		t.Fatal("fresh job did not submit")
	}
}

type testPassVerifier struct{}

func (testPassVerifier) Verify(context.Context, captcha.CaptchaToken) error { return nil }

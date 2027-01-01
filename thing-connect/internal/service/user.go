package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"thing-connect/internal/captcha"
	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/mailer"
	"thing-connect/internal/sendlimit"
	"thing-connect/internal/store"
)

// DeviceInfo is the service-layer device list item (online status added by service).
type DeviceInfo struct {
	FirmwareFamily  *string                               `json:"firmware_family,omitempty"`
	BuildNumber     *uint32                               `json:"build_number,omitempty"`
	Profiles        map[string]map[string]json.RawMessage `json:"profiles"`
	Hardware        *deviceprofile.Hardware               `json:"hardware,omitempty"`
	FirmwareVersion *string                               `json:"firmware_version,omitempty"`
	DeviceID        string                                `json:"device_id"`
	DeviceName      string                                `json:"device_name"`
	Status          int8                                  `json:"status"`
	MAC             string                                `json:"mac"`
	BindTime        *string                               `json:"bind_time"`
	Online          bool                                  `json:"online"`
}

// OnlineChecker allows service to check device online status without importing mqttc.
type OnlineChecker interface {
	DeviceOnline(ctx context.Context, deviceIDs []string) (map[string]bool, error)
}

// UserCache keeps code publication and failed-delivery cleanup in one adapter.
// Delivery IDs distinguish overlapping sends even if their six-digit codes match.
type UserCache interface {
	store.CacheStore
	ReserveEmailSend(context.Context, string, string, sendlimit.Policy) (time.Duration, error)
	// Reserve both failure budgets before checking the password. ErrRateLimit
	// means admission was denied. Release when credentials are verified or
	// authentication could not run.
	ReserveEmailLoginAttempt(ctx context.Context, sourceIP, accountSource string, ipMax, accountSourceMax int, window time.Duration) (release func(context.Context) error, err error)
	SetEmailCodeDelivery(context.Context, string, string, string, time.Duration) error
	DiscardEmailCodeDelivery(context.Context, string, string) error
	ConsumeRegistrationEmailCode(ctx context.Context, email, code string, maxAttempts int) (consumed, exhausted bool, err error)
	SetRegistrationGrant(context.Context, string, time.Duration) error
	ConsumeRegistrationGrant(context.Context, string) (bool, error)
}

// UserService handles user registration, login, and quota.
type UserService struct {
	RecordActiveUser        func(int64)
	RecordUserLogin         func(int64)
	user                    store.UserStore
	cache                   UserCache
	captcha                 captcha.Verifier
	loginCaptchaDisabled    bool
	mailer                  mailer.Mailer
	passwordResetEmailQueue PasswordResetEmailQueue
	jwtSecret               string
	cfg                     ServiceConfig
	runtimeMu               sync.RWMutex
	templates               map[string]EmailTemplate
	emailPolicy             sendlimit.Policy
	defaultBindQuota        int
}

type EmailTemplate struct {
	Enabled  bool
	Subject  string
	HTMLBody string
	TextBody string
}

// PasswordResetEmailQueue accepts a public reset request for asynchronous
// delivery. It deliberately receives every valid request before account
// lookup, keeping the HTTP path independent of account existence.
type PasswordResetEmailQueue interface {
	Enqueue(ctx context.Context, email string) error
}

const (
	passwordResetMailQueueSize = 256
	passwordResetMailWorkers   = 2

	loginWindow             = 15 * time.Minute
	loginAttemptsPerIP      = 40
	loginAttemptsPerAccount = 10
	// Bcrypt at the same cost as new accounts, used only for absent users.
	dummyEmailPasswordHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"
)

// PasswordResetMailGate admits at most one pending reset delivery per email
// across all user-server instances, so concurrent requests do not send
// several mails whose codes overwrite each other.
type PasswordResetMailGate interface {
	// Acquire reserves email for ttl; acquired=false means a delivery is
	// already pending. The token identifies this reservation for Release.
	Acquire(ctx context.Context, email string, ttl time.Duration) (token string, acquired bool, err error)
	// Release drops the reservation only while it still carries token.
	Release(ctx context.Context, email, token string) error
}

const (
	// passwordResetMailPendingTTL bounds how long a crashed instance can
	// block new reset mails for one address.
	passwordResetMailPendingTTL  = 2 * time.Minute
	passwordResetMailGateTimeout = 5 * time.Second
)

type passwordResetMailJob struct {
	audit sendAudit
	email string
	token string
}

// InMemoryPasswordResetEmailQueue keeps the public request path independent
// of account lookup and SMTP without adding persistent application state. A
// user can safely request a new code if a process restart drops a queued job.
type InMemoryPasswordResetEmailQueue struct {
	jobs    chan passwordResetMailJob
	slots   chan struct{} // Reserve space so admission is logged before a worker can finish.
	deliver func(context.Context, string) error
	gate    PasswordResetMailGate
}

func NewInMemoryPasswordResetEmailQueue(
	deliver func(context.Context, string) error,
	gate PasswordResetMailGate,
) (*InMemoryPasswordResetEmailQueue, error) {
	if deliver == nil || gate == nil {
		return nil, errors.New("password reset email queue requires a delivery function and a gate")
	}
	return &InMemoryPasswordResetEmailQueue{
		jobs:    make(chan passwordResetMailJob, passwordResetMailQueueSize),
		slots:   make(chan struct{}, passwordResetMailQueueSize),
		deliver: deliver,
		gate:    gate,
	}, nil
}

func (q *InMemoryPasswordResetEmailQueue) Enqueue(ctx context.Context, email string) error {
	token, acquired, err := q.gate.Acquire(ctx, email, passwordResetMailPendingTTL)
	if err != nil {
		return fmt.Errorf("password reset mail gate: %w", err)
	}
	audit, _ := ctx.Value(sendAuditKey{}).(sendAudit)
	if !acquired {
		audit.log("skipped")
		return nil
	}
	select {
	case q.slots <- struct{}{}:
		audit.log("queued")
		q.jobs <- passwordResetMailJob{email: email, token: token, audit: audit}
		return nil
	default:
		q.release(passwordResetMailJob{email: email, token: token})
		return ErrPasswordResetMailQueueFull
	}
}

func (q *InMemoryPasswordResetEmailQueue) release(job passwordResetMailJob) {
	ctx, cancel := context.WithTimeout(context.Background(), passwordResetMailGateTimeout)
	defer cancel()
	if err := q.gate.Release(ctx, job.email, job.token); err != nil {
		slog.Warn("password reset mail gate release failed")
	}
}

// Run processes password-reset email jobs until ctx is cancelled. Delivery
// errors are logged; users can request another verification code to retry.
func (q *InMemoryPasswordResetEmailQueue) Run(ctx context.Context) {
	var workers sync.WaitGroup
	for i := 0; i < passwordResetMailWorkers; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			q.runWorker(ctx)
		}()
	}
	workers.Wait()
}

func (q *InMemoryPasswordResetEmailQueue) runWorker(ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case job := <-q.jobs:
			<-q.slots
			// Finish an admitted SMTP operation before releasing its gate on shutdown.
			deliveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			err := q.deliver(context.WithValue(deliveryCtx, sendAuditKey{}, job.audit), job.email)
			cancel()
			q.release(job)
			if err != nil {
				slog.Warn("password reset email delivery failed")
			}
		}
	}
}

func NewUserService(
	user store.UserStore,
	cache UserCache,
	captcha captcha.Verifier,
	mailer mailer.Mailer,
	jwtSecret string,
	cfg ServiceConfig,
) *UserService {
	policy, _ := sendlimit.Email([]byte(sendlimit.EmailDefault))
	return &UserService{
		user:             user,
		cache:            cache,
		captcha:          captcha,
		mailer:           mailer,
		jwtSecret:        jwtSecret,
		cfg:              cfg,
		templates:        map[string]EmailTemplate{},
		emailPolicy:      policy,
		defaultBindQuota: cfg.QuotaPerUser,
	}
}

// CaptchaEnforced excludes both explicit opt-out and unavailable state.
func (s *UserService) CaptchaEnforced() bool {
	s.runtimeMu.RLock()
	defer s.runtimeMu.RUnlock()
	return s.captcha != nil && !s.loginCaptchaDisabled
}

func (s *UserService) UpdateCaptcha(value captcha.Verifier) {
	s.runtimeMu.Lock()
	s.captcha = value
	s.loginCaptchaDisabled = false
	s.runtimeMu.Unlock()
}

// DisableLoginCaptcha is only for an explicitly disabled captcha publication.
// A missing verifier alone never exempts password login or code delivery.
func (s *UserService) DisableLoginCaptcha() {
	s.runtimeMu.Lock()
	defer s.runtimeMu.Unlock()
	s.captcha = nil
	s.loginCaptchaDisabled = true
}

func (s *UserService) UpdateMailer(value mailer.Mailer) {
	s.runtimeMu.Lock()
	s.mailer = value
	s.runtimeMu.Unlock()
}

func (s *UserService) UpdateEmailCodeTTL(value time.Duration) {
	s.runtimeMu.Lock()
	s.cfg.CodeTTL = value
	s.runtimeMu.Unlock()
}

func (s *UserService) UpdateTokenTTL(value time.Duration) {
	s.runtimeMu.Lock()
	s.cfg.TokenExpiry = value
	s.runtimeMu.Unlock()
}

func (s *UserService) UpdateDefaultBindQuota(value int) {
	s.runtimeMu.Lock()
	s.defaultBindQuota = value
	s.runtimeMu.Unlock()
}

func (s *UserService) UpdateEmailRateLimit(p sendlimit.Policy) {
	s.runtimeMu.Lock()
	defer s.runtimeMu.Unlock()
	s.emailPolicy = p
}

func (s *UserService) UpdateEmailTemplate(key string, value EmailTemplate) {
	s.runtimeMu.Lock()
	s.templates[key] = value
	s.runtimeMu.Unlock()
}

func (s *UserService) runtimeSnapshot() (captcha.Verifier, mailer.Mailer, ServiceConfig, map[string]EmailTemplate, sendlimit.Policy) {
	s.runtimeMu.RLock()
	defer s.runtimeMu.RUnlock()
	templates := make(map[string]EmailTemplate, len(s.templates))
	for key, value := range s.templates {
		templates[key] = value
	}
	return s.captcha, s.mailer, s.cfg, templates, s.emailPolicy
}

// SetPasswordResetEmailQueue enables asynchronous reset-email delivery. It
// must be called during application startup before requests are served.
func (s *UserService) SetPasswordResetEmailQueue(queue PasswordResetEmailQueue) {
	s.passwordResetEmailQueue = queue
}

func verifyCaptcha(ctx context.Context, verifier captcha.Verifier, token captcha.CaptchaToken) error {
	if verifier == nil {
		return ErrCaptchaUnavailable
	}
	err := verifier.Verify(ctx, token)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, captcha.ErrVerifyFailed):
		return ErrCaptchaFailed
	default:
		// Provider SDK errors can embed the signed request or response.
		slog.WarnContext(ctx, "captcha verification service unavailable")
		return ErrCaptchaUnavailable
	}
}

// SendCode verifies the captcha token, applies the shared email/IP send limit,
// then sends a 6-digit registration code.
// The code is stored in Redis under key "email_code:{email}" with TTL = cfg.CodeTTL.
func (s *UserService) SendCode(ctx context.Context, email, clientIP string, tok captcha.CaptchaToken) error {
	email = normalizeEmail(email)
	audit, err := s.admitEmail(ctx, email, clientIP, "registration", tok)
	if err != nil {
		return err
	}
	err = s.sendEmailCode(ctx, email, email, "registration", registrationCodeEmail)
	if err != nil {
		audit.log("error")
	} else {
		audit.log("sent")
	}
	return err
}

// SendPasswordResetCode validates and rate-limits the public request, then queues it for
// asynchronous delivery. It does not look up the account or contact SMTP on
// the request path, so the response cannot reveal whether an email is
// registered.
func (s *UserService) SendPasswordResetCode(ctx context.Context, email, clientIP string, tok captcha.CaptchaToken) error {
	email = normalizeEmail(email)
	audit, err := s.admitEmail(ctx, email, clientIP, "password_reset", tok)
	if err != nil {
		return err
	}
	if s.passwordResetEmailQueue == nil {
		audit.log("error")
		return errors.New("reset queue unavailable")
	}
	if err := s.passwordResetEmailQueue.Enqueue(context.WithValue(ctx, sendAuditKey{}, audit), email); err != nil {
		if errors.Is(err, ErrPasswordResetMailQueueFull) {
			audit.log("not_sent")
			return ErrRateLimit
		}
		audit.log("error")
		return errors.New("reset queue admission failed")
	}
	return nil
}

// DeliverPasswordResetCode checks eligibility only after asynchronous admission.
func (s *UserService) DeliverPasswordResetCode(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	audit, public := ctx.Value(sendAuditKey{}).(sendAudit)
	user, err := s.user.GetUserByEmail(ctx, email)
	if err != nil {
		audit.log("error")
		return errors.New("reset account lookup failed")
	}
	if user == nil || user.Status != 1 {
		audit.log("skipped")
		return nil
	}
	if public {
		verifier, _, _, _, _ := s.runtimeSnapshot()
		if verifier == nil {
			audit.log("not_sent")
			return ErrCaptchaUnavailable
		}
	}
	err = s.sendEmailCode(ctx, email, passwordResetCodeKey(email), "password_reset", passwordResetCodeEmail)
	if err != nil {
		audit.log("error")
	} else {
		audit.log("sent")
	}
	return err
}

type emailCodeMessage struct {
	subject string
	body    string
	html    string
}

func (s *UserService) sendEmailCode(
	ctx context.Context,
	email, cacheKey string,
	templateKey string,
	buildMessage func(code string, ttl time.Duration) emailCodeMessage,
) error {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return fmt.Errorf("service.SendCode rand: %w", err)
	}
	code := fmt.Sprintf("%06d", n.Int64())
	generation := make([]byte, 16)
	if _, err := rand.Read(generation); err != nil {
		return fmt.Errorf("email delivery generation: %w", err)
	}
	delivery := fmt.Sprintf("%x", generation)
	_, activeMailer, cfg, templates, _ := s.runtimeSnapshot()
	if err := s.cache.SetEmailCodeDelivery(ctx, cacheKey, code, delivery, cfg.CodeTTL); err != nil {
		return errors.New("verification email delivery failed")
	}

	message := buildMessage(code, cfg.CodeTTL)
	if template, ok := templates[templateKey]; ok {
		if !template.Enabled {
			_ = s.cache.DiscardEmailCodeDelivery(ctx, cacheKey, delivery)
			return errors.New("email template is disabled")
		}
		message = renderEmailTemplate(template, code, cfg.CodeTTL)
	}
	var sendErr error
	if richMailer, ok := activeMailer.(mailer.RichMailer); ok && strings.TrimSpace(message.html) != "" {
		sendErr = richMailer.SendMessage(ctx, email, message.subject, message.body, message.html)
	} else {
		sendErr = activeMailer.Send(ctx, email, message.subject, message.body)
	}
	if sendErr != nil {
		_ = s.cache.DiscardEmailCodeDelivery(ctx, cacheKey, delivery)
		return errors.New("verification email delivery failed")
	}
	return nil
}

const emailSource = "TiRTC 体验平台"

func registrationCodeEmail(code string, ttl time.Duration) emailCodeMessage {
	return emailCodeMessage{
		subject: "【TiRTC 体验平台】注册验证码",
		body: fmt.Sprintf(`您好：

您正在注册 TiRTC 体验平台账号，本次注册验证码为：%s。
验证码将在 %s 后失效，请勿向任何人透露。

若非本人操作，请忽略此邮件。

来源：%s`, code, formatCodeTTL(ttl), emailSource),
	}
}

func passwordResetCodeEmail(code string, ttl time.Duration) emailCodeMessage {
	return emailCodeMessage{
		subject: "【TiRTC 体验平台】找回密码验证码",
		body: fmt.Sprintf(`您好：

您正在重置 TiRTC 体验平台账号密码，本次找回密码验证码为：%s。
验证码将在 %s 后失效，请勿向任何人透露。

若非本人操作，请忽略此邮件；如有疑问，请联系平台管理员。

来源：%s`, code, formatCodeTTL(ttl), emailSource),
	}
}

func formatCodeTTL(ttl time.Duration) string {
	seconds := int(ttl.Round(time.Second).Seconds())
	if seconds <= 0 {
		return "短时间"
	}
	minutes, seconds := seconds/60, seconds%60
	if minutes == 0 {
		return fmt.Sprintf("%d 秒", seconds)
	}
	if seconds == 0 {
		return fmt.Sprintf("%d 分钟", minutes)
	}
	return fmt.Sprintf("%d 分 %d 秒", minutes, seconds)
}

func renderEmailTemplate(template EmailTemplate, code string, ttl time.Duration) emailCodeMessage {
	minutes := int((ttl + time.Minute - 1) / time.Minute)
	replacements := map[string]string{"code": code, "expires_in_minutes": fmt.Sprint(minutes), "product_name": emailSource, "support_email": ""}
	render := func(value string) string {
		return emailTemplateToken.ReplaceAllStringFunc(value, func(token string) string {
			parts := emailTemplateToken.FindStringSubmatch(token)
			return replacements[parts[1]]
		})
	}
	textBody := render(template.TextBody)
	htmlBody := render(template.HTMLBody)
	if textBody == "" {
		textBody = htmlBody
	}
	return emailCodeMessage{subject: render(template.Subject), body: textBody, html: htmlBody}
}

var emailTemplateToken = regexp.MustCompile(`\{\{\s*(code|expires_in_minutes|product_name|support_email)\s*\}\}`)

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func passwordResetCodeKey(email string) string { return "password_reset:" + normalizeEmail(email) }

const (
	passwordResetEmailMaxAttempts = 5
	passwordResetIPMaxAttempts    = 20
)

func (s *UserService) limitEmailCodeSend(ctx context.Context, email, clientIP string, policy sendlimit.Policy) error {
	ip := canonicalIP(clientIP)
	if ip == "" {
		return ErrRateLimit
	}
	local, domain, _ := strings.Cut(email, "@")
	base, _, _ := strings.Cut(local, "+")
	if base == "" {
		base = local
	}

	return sendAdmission(s.cache.ReserveEmailSend(ctx, base+"@"+domain, ip, policy))
}

type SendLimitError struct{ RetryAfter time.Duration }

func (*SendLimitError) Error() string { return ErrRateLimit.Error() }
func (*SendLimitError) Unwrap() error { return ErrRateLimit }

func sendAdmission(wait time.Duration, err error) error {
	if err != nil {
		return errors.New("verification code admission unavailable")
	}
	if wait > 0 {
		return &SendLimitError{RetryAfter: wait}
	}
	return nil
}

// Register validates the email code, then creates the user.
func (s *UserService) Register(ctx context.Context, email, password, code, clientIP string) (string, int64, error) {
	if len(password) > 72 {
		return "", 0, ErrPhonePassword
	}
	email = normalizeEmail(email)
	if err := s.consumeRegistrationEmailCode(ctx, email, code, clientIP); err != nil {
		return "", 0, err
	}
	return s.createEmailAccount(ctx, email, password, clientIP)
}

func (s *UserService) RegisterVerified(ctx context.Context, email, password, registrationToken, clientIP string) (string, int64, error) {
	if len(password) > 72 {
		return "", 0, ErrPhonePassword
	}
	email = normalizeEmail(email)
	if err := s.consumeRegistrationToken(ctx, "email", email, registrationToken); err != nil {
		return "", 0, err
	}
	return s.createEmailAccount(ctx, email, password, clientIP)
}

func (s *UserService) ensureEmailAvailable(ctx context.Context, email string) error {
	existing, err := s.user.GetUserByEmail(ctx, email)
	if err != nil {
		return fmt.Errorf("registration email availability: %w", err)
	}
	if existing != nil {
		return ErrUserExists
	}
	return nil
}

func (s *UserService) createEmailAccount(ctx context.Context, email, password, clientIP string) (string, int64, error) {
	if err := s.ensureEmailAvailable(ctx, email); err != nil {
		return "", 0, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", 0, fmt.Errorf("service.Register bcrypt: %w", err)
	}

	s.runtimeMu.RLock()
	defaultQuota := s.defaultBindQuota
	s.runtimeMu.RUnlock()
	userID, err := s.user.CreateUser(ctx, email, string(hash), defaultQuota, canonicalIP(clientIP))
	if err != nil {
		return "", 0, fmt.Errorf("service.Register CreateUser: %w", err)
	}

	tok, err := s.issueJWT(userID, 1)
	if err != nil {
		return "", 0, fmt.Errorf("service.Register issueJWT: %w", err)
	}
	if s.RecordActiveUser != nil {
		s.RecordActiveUser(userID)
	}
	return tok, userID, nil
}

// Login verifies the captcha token, then authenticates the user.
func (s *UserService) Login(ctx context.Context, email, password string, tok captcha.CaptchaToken) (string, int64, error) {
	email = normalizeEmail(email)
	s.runtimeMu.RLock()
	verifier, disabled := s.captcha, s.loginCaptchaDisabled
	s.runtimeMu.RUnlock()
	if !disabled {
		if err := verifyCaptcha(ctx, verifier, tok); err != nil {
			return "", 0, err
		}
	}
	ip := canonicalIP(tok.UserIP)
	accountSource := fmt.Sprintf("%x", sha256.Sum256([]byte(email+"\x00"+ip)))
	release, err := s.cache.ReserveEmailLoginAttempt(ctx, ip, accountSource, loginAttemptsPerIP, loginAttemptsPerAccount, loginWindow)
	if err != nil {
		return "", 0, fmt.Errorf("email login rate limit: %w", err)
	}
	if len(password) == 0 || len(password) > 72 {
		return "", 0, ErrInvalidCreds
	}

	user, err := s.user.GetUserByEmail(ctx, email)
	if err != nil {
		releaseEmailLoginAttempt(ctx, release)
		return "", 0, fmt.Errorf("service.Login GetUserByEmail: %w", err)
	}
	hash := dummyEmailPasswordHash
	if user != nil {
		hash = user.Password
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil || user == nil {
		return "", 0, ErrInvalidCreds
	}

	releaseEmailLoginAttempt(ctx, release)
	if user.Status != 1 {
		return "", 0, ErrAccountDisabled
	}
	return s.finishLogin(ctx, user.ID, user.AuthRevision, tok.UserIP)
}

func releaseEmailLoginAttempt(ctx context.Context, release func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := release(ctx); err != nil {
		slog.WarnContext(ctx, "email login attempt release failed")
	}
}

func (s *UserService) finishLogin(ctx context.Context, userID, revision int64, ip string) (string, int64, error) {
	jwtTok, err := s.issueJWT(userID, revision)
	if err != nil {
		return "", 0, fmt.Errorf("service.Login issueJWT: %w", err)
	}
	if err := s.user.RecordLogin(ctx, userID, canonicalIP(ip), time.Now().UTC()); err != nil {
		return "", 0, fmt.Errorf("service.Login RecordLogin: %w", err)
	}
	if s.RecordUserLogin != nil {
		s.RecordUserLogin(userID)
	}
	return jwtTok, userID, nil
}

// ResetPassword verifies a password-reset code and replaces the stored bcrypt
// password hash. Reset codes use a separate cache key from registration codes.
func (s *UserService) ResetPassword(ctx context.Context, email, password, code, clientIP string) error {
	email = normalizeEmail(email)
	if err := s.limitPasswordResetAttempts(ctx, email, clientIP); err != nil {
		return err
	}
	if len(password) > 72 {
		return ErrPhonePassword
	}
	consumed, err := s.cache.ConsumeEmailCode(ctx, passwordResetCodeKey(email), code)
	if err != nil {
		return fmt.Errorf("service.ResetPassword ConsumeEmailCode: %w", err)
	}
	if !consumed {
		return ErrInvalidCode
	}
	user, err := s.user.GetUserByEmail(ctx, email)
	if err != nil {
		return fmt.Errorf("service.ResetPassword GetUserByEmail: %w", err)
	}
	if user == nil {
		return ErrAccountNotRegistered
	}
	if user.Status != 1 {
		return ErrAccountDisabled
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("service.ResetPassword bcrypt: %w", err)
	}
	updated, err := s.user.ResetEmailUserPassword(ctx, user.ID, user.AuthRevision, string(hash))
	if err != nil {
		return fmt.Errorf("service.ResetPassword ResetEmailUserPassword: %w", err)
	}
	if !updated {
		return ErrInvalidCode
	}
	return nil
}

func (s *UserService) limitPasswordResetAttempts(ctx context.Context, email, clientIP string) error {
	_, _, cfg, _, _ := s.runtimeSnapshot()
	emailAttempts, err := s.cache.IncrRateLimitAttempt(ctx, "password-reset:verify:email:"+email, cfg.CodeTTL)
	if err != nil {
		return fmt.Errorf("service.ResetPassword email rate limit: %w", err)
	}
	if emailAttempts > passwordResetEmailMaxAttempts {
		return ErrRateLimit
	}
	ipAttempts, err := s.cache.IncrRateLimitAttempt(ctx, "password-reset:verify:ip:"+clientIP, cfg.CodeTTL)
	if err != nil {
		return fmt.Errorf("service.ResetPassword IP rate limit: %w", err)
	}
	if ipAttempts > passwordResetIPMaxAttempts {
		return ErrRateLimit
	}
	return nil
}

func (s *UserService) Quota(ctx context.Context, userID int64) (int, error) {
	q, err := s.user.GetQuota(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("service.Quota: %w", err)
	}
	return q, nil
}

func (s *UserService) DeviceList(ctx context.Context, userID int64, checker OnlineChecker) ([]DeviceInfo, error) {
	rows, err := s.user.GetDeviceList(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("service.DeviceList: %w", err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.DeviceID != "" {
			ids = append(ids, row.DeviceID)
		}
	}
	online, err := checker.DeviceOnline(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "device list presence unavailable", "err", err)
		return nil, ErrPresenceUnavailable
	}
	result := make([]DeviceInfo, 0, len(rows))
	for _, r := range rows {
		metadata := deviceprofile.PublicMetadata(r.Profiles)
		di := DeviceInfo{
			Profiles:        deviceprofile.Public(r.Profiles),
			Hardware:        metadata.Hardware,
			FirmwareFamily:  metadata.FirmwareFamily,
			BuildNumber:     metadata.BuildNumber,
			FirmwareVersion: metadata.FirmwareVersion,
			DeviceID:        r.DeviceID,
			Online:          online[r.DeviceID],
			DeviceName:      r.DeviceName,
			Status:          r.Status,
			MAC:             r.MAC,
			BindTime:        r.BindTime,
		}
		result = append(result, di)
	}
	return result, nil
}

func (s *UserService) UpdateDeviceName(
	ctx context.Context, userID int64, deviceID, deviceName string,
) error {
	updated, err := s.user.UpdateDeviceName(ctx, userID, deviceID, deviceName)
	if err != nil {
		return fmt.Errorf("service.UpdateDeviceName: %w", err)
	}
	if !updated {
		return ErrDeviceNotFound
	}
	return nil
}

func (s *UserService) issueJWT(userID, authRevision int64) (string, error) {
	_, _, cfg, _, _ := s.runtimeSnapshot()
	claims := jwt.MapClaims{
		"user_id":       userID,
		"auth_revision": authRevision,
		"exp":           time.Now().Add(cfg.TokenExpiry).Unix(),
		"iat":           time.Now().Unix(),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString([]byte(s.jwtSecret))
	if err != nil {
		return "", fmt.Errorf("issueJWT: %w", err)
	}
	return signed, nil
}

func canonicalIP(value string) string {
	ip, err := netip.ParseAddr(value)
	if err != nil {
		return ""
	}
	return ip.WithZone("").Unmap().String()
}

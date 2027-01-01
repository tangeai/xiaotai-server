package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/text/unicode/norm"

	"thing-connect/internal/captcha"
	"thing-connect/internal/sendlimit"
	"thing-connect/internal/smslog"
)

var (
	mainlandPhone           = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
	ErrMainlandPhone        = errors.New("请输入中国大陆手机号，其他地区请使用邮箱")
	ErrPhoneExists          = errors.New("该手机号已注册")
	ErrPhonePassword        = errors.New("请输入至少 6 位且不超过 72 字节的密码")
	ErrPhoneAuthUnavailable = errors.New("手机号服务暂不可用，请稍后重试")
)

type PhoneUser struct {
	ID           int64  `db:"id"`
	Password     string `db:"password"`
	Status       int8   `db:"status"`
	AuthRevision int64  `db:"auth_revision"`
}

type PhoneUserStore interface {
	PhoneUser(context.Context, string) (*PhoneUser, error)
	CreatePhoneUser(ctx context.Context, phone, passwordHash string, quota int, ip string) (int64, error)
	ResetPhoneUserPassword(ctx context.Context, id, revision int64, passwordHash string) (bool, error)
}

type SMSDeliveryLog interface {
	Start(ctx context.Context, phoneMask string, purpose PhoneCodePurpose) (int64, error)
	Finish(ctx context.Context, id int64, outcome smslog.Outcome) error
	DiscardQueued(ctx context.Context, ids []int64) error
	Reconcile(ctx context.Context) (smslog.Backlog, error)
}

type phoneCodeJob struct {
	audit   sendAudit
	id      int64
	phone   string
	purpose PhoneCodePurpose
	queued  time.Time
}

type PhoneAuth struct {
	accounts PhoneUserStore
	users    *UserService
	codes    *PhoneCodes
	log      SMSDeliveryLog
	dummy    []byte

	mu             sync.Mutex
	verifier       captcha.Verifier
	webID          string
	miniID         string
	sender         PhoneCodeSender
	jobs           chan *phoneCodeJob
	slots          chan struct{}
	pending        map[*phoneCodeJob]struct{}
	stopping       bool
	recovery       smslog.Backlog
	recoveryFailed bool
}

func NewPhoneAuth(accounts PhoneUserStore, users *UserService, codes *PhoneCodes, log SMSDeliveryLog) (*PhoneAuth, error) {
	if accounts == nil || users == nil || codes == nil || log == nil {
		return nil, errors.New("phone authentication requires account, user, code and SMS log dependencies")
	}
	dummy, err := bcrypt.GenerateFromPassword([]byte("unused phone authentication password"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	const queueSize = 128
	return &PhoneAuth{accounts: accounts, users: users, codes: codes, dummy: dummy, log: log,
		jobs: make(chan *phoneCodeJob, queueSize), slots: make(chan struct{}, queueSize), pending: make(map[*phoneCodeJob]struct{})}, nil
}

func (s *PhoneAuth) UpdateCaptcha(verifier captcha.Verifier, webID, miniID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.verifier, s.webID, s.miniID = verifier, webID, miniID
}

func (s *PhoneAuth) UpdateSender(sender PhoneCodeSender) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sender = sender
}

func (s *PhoneAuth) verifyHuman(ctx context.Context, tok captcha.CaptchaToken, sending bool) error {
	s.mu.Lock()
	verifier, webID, miniID, sender := s.verifier, s.webID, s.miniID, s.sender
	s.mu.Unlock()
	if verifier == nil || (sending && sender == nil) {
		return ErrPhoneAuthUnavailable
	}
	id := tok.Metadata["captcha_id"]
	if tok.Provider != "yidun" || tok.Token == "" || id == "" || (id != webID && id != miniID) {
		return ErrCaptchaFailed
	}
	return verifyCaptcha(ctx, verifier, tok)
}

func NormalizeMainlandPhone(phone string) (string, error) {
	phone = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return r
	}, norm.NFKC.String(phone))
	for _, prefix := range []string{"+86", "0086", "86"} {
		if strings.HasPrefix(phone, prefix) {
			phone = strings.TrimPrefix(phone, prefix)
			break
		}
	}
	if !mainlandPhone.MatchString(phone) {
		return "", ErrMainlandPhone
	}
	return "+86" + phone, nil
}

func (s *PhoneAuth) RequestCode(ctx context.Context, purpose PhoneCodePurpose, phone string, tok captcha.CaptchaToken) (result error) {
	audit := newSendAudit(ctx, tok.UserIP, "***", "sms", "unknown", "yidun")
	defer func() {
		if result != nil {
			audit.log("not_sent")
		}
	}()
	phone, err := NormalizeMainlandPhone(phone)
	if err != nil {
		return err
	}
	if !validPhoneCodeTarget(purpose, phone) {
		return ErrInvalidCode
	}
	national := strings.TrimPrefix(phone, "+86")
	mask := national[:3] + "****" + national[len(national)-4:]
	audit.purpose = string(purpose)
	audit.target = mask
	err = s.verifyHuman(ctx, tok, true)
	audit.human = checkResult(err)
	if err != nil {
		return err
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return ErrRateLimit
	}
	err = s.codes.AllowSend(ctx, phone, tok.UserIP)
	audit.rate = checkResult(err)
	if err != nil {
		<-s.slots
		return err
	}
	requestedAt := time.Now()

	recordCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	id, err := s.log.Start(recordCtx, mask, purpose)
	cancel()
	if err != nil {
		<-s.slots
		// Keep admission limits when the INSERT result is unknown. There may
		// already be a processing row and a retry must respect the cooldown.
		slog.WarnContext(ctx, "短信提交记录创建失败")
		return ErrPhoneAuthUnavailable
	}
	job := &phoneCodeJob{audit: audit, id: id, phone: phone, purpose: purpose, queued: requestedAt}
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		<-s.slots
		s.finish(ctx, job, smslog.Outcome{Status: smslog.NotSent, Reason: "queue_stopped"})
		return ErrPhoneAuthUnavailable
	}
	s.pending[job] = struct{}{}
	audit.log("queued")
	s.jobs <- job
	s.mu.Unlock()
	return nil
}

// Run performs account checks and delivery off the HTTP request path.
func (s *PhoneAuth) Run(ctx context.Context) {
	var workers sync.WaitGroup
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for ctx.Err() == nil {
				select {
				case <-ctx.Done():
					return
				case job := <-s.jobs:
					<-s.slots
					outcome := s.deliver(ctx, job)
					delivery := string(outcome.Status)
					switch outcome.Reason {
					case "account_ineligible":
						delivery = "skipped"
					case "account_lookup_failed":
						delivery = "error"
					}
					job.audit.log(delivery)
					s.finish(ctx, job, outcome)
				}
			}
		}()
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	if ctx.Err() == nil {
		s.reconcile(ctx)
	}
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-ticker.C:
			s.reconcile(ctx)
		}
	}

	s.mu.Lock()
	s.stopping = true
	s.mu.Unlock()
	workers.Wait()
	s.discardQueue(ctx)
}

func (s *PhoneAuth) discardQueue(ctx context.Context) {
	s.mu.Lock()
	ids := make([]int64, 0, len(s.jobs))
	for len(s.jobs) > 0 {
		job := <-s.jobs
		<-s.slots
		job.audit.log("not_sent")
		ids = append(ids, job.id)
		delete(s.pending, job)
	}
	s.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.log.DiscardQueued(recordCtx, ids); err != nil {
		slog.WarnContext(recordCtx, "停机时短信排队记录更新失败", "count", len(ids))
	}
}

func (s *PhoneAuth) finish(ctx context.Context, job *phoneCodeJob, outcome smslog.Outcome) {
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if provider := outcome.Provider; provider.Category != "" {
		level := slog.LevelInfo
		if outcome.Status != smslog.Accepted || outcome.Reason != "" {
			level = slog.LevelWarn
		}
		slog.Log(recordCtx, level, "阿里云短信提交结果",
			"record_id", job.id, "purpose", string(job.purpose), "status", string(outcome.Status), "reason", outcome.Reason,
			"provider_category", provider.Category, "provider_code", provider.Code, "provider_http_status", provider.HTTPStatus,
			"provider_request_id_fingerprint", provider.RequestIDFingerprint, "provider_biz_id_fingerprint", provider.BizIDFingerprint)
	}
	if err := s.log.Finish(recordCtx, job.id, outcome); err != nil {
		slog.WarnContext(recordCtx, "短信提交记录更新失败", "record_id", job.id)
	}
	s.mu.Lock()
	delete(s.pending, job)
	s.mu.Unlock()
}

func (s *PhoneAuth) reconcile(ctx context.Context) {
	sampleCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	backlog, err := s.log.Reconcile(sampleCtx)
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recoveryFailed = err != nil
	if err != nil {
		slog.WarnContext(sampleCtx, "短信提交记录恢复失败")
		return
	}
	s.recovery = backlog
}

func (s *PhoneAuth) deliver(ctx context.Context, job *phoneCodeJob) smslog.Outcome {
	ctx, cancel := context.WithDeadline(ctx, job.queued.Add(time.Minute))
	defer cancel()
	s.mu.Lock()
	sender, verifier := s.sender, s.verifier
	s.mu.Unlock()
	if ctx.Err() != nil {
		return smslog.Outcome{Status: smslog.NotSent, Reason: "queue_expired"}
	}
	if sender == nil || verifier == nil {
		return smslog.Outcome{Status: smslog.NotSent, Reason: "provider_unavailable"}
	}
	if job.purpose == PhonePasswordReset {
		user, err := s.accounts.PhoneUser(ctx, job.phone)
		if err != nil {
			return smslog.Outcome{Status: smslog.NotSent, Reason: "account_lookup_failed"}
		}
		if user == nil || user.Status != 1 {
			return smslog.Outcome{Status: smslog.NotSent, Reason: "account_ineligible"}
		}
	}
	return s.codes.Deliver(ctx, sender, job.purpose, job.phone)
}

func (s *PhoneAuth) Metrics() map[string]int64 {
	now := time.Now()
	count, oldest := s.backlog(now)
	s.mu.Lock()
	recovery := s.recovery
	s.mu.Unlock()
	return map[string]int64{
		"sms_pending": int64(count), "sms_oldest_wait_seconds": int64(oldest.Seconds()), "sms_sampled_unix": now.Unix(),
		"sms_recovery_pending": recovery.Count, "sms_recovery_oldest_wait_seconds": int64(recovery.Oldest.Seconds()),
		"sms_recovery_sampled_unix": recovery.SampledUnix,
	}
}

func (s *PhoneAuth) QueueHealth(context.Context) error {
	if _, oldest := s.backlog(time.Now()); oldest >= 45*time.Second {
		return errors.New("短信验证码队列等待超时")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recoveryFailed || s.recovery.Count > 0 {
		return errors.New("短信提交记录恢复积压")
	}
	return nil
}

func (s *PhoneAuth) backlog(now time.Time) (int, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var oldest time.Duration
	for job := range s.pending {
		oldest = max(oldest, now.Sub(job.queued))
	}
	return len(s.pending), oldest
}

func (s *PhoneAuth) Register(ctx context.Context, phone, password, code, ip string) (string, int64, error) {
	phone, err := NormalizeMainlandPhone(phone)
	if err != nil {
		return "", 0, err
	}
	if err := s.consume(ctx, PhoneRegistration, phone, password, code, ip); err != nil {
		return "", 0, err
	}
	return s.createPhoneAccount(ctx, phone, password, ip)
}

func (s *PhoneAuth) VerifyRegistration(ctx context.Context, phone, code, ip string) (string, error) {
	phone, err := NormalizeMainlandPhone(phone)
	if err != nil {
		return "", err
	}
	if err := s.codes.Consume(ctx, PhoneRegistration, phone, code, ip); err != nil {
		return "", err
	}
	existing, err := s.accounts.PhoneUser(ctx, phone)
	if err != nil {
		return "", fmt.Errorf("registration phone availability: %w", err)
	}
	if existing != nil {
		return "", ErrPhoneExists
	}
	return s.users.issueRegistrationToken(ctx, "phone", phone)
}

func (s *PhoneAuth) RegisterVerified(ctx context.Context, phone, password, registrationToken, ip string) (string, int64, error) {
	phone, err := NormalizeMainlandPhone(phone)
	if err != nil {
		return "", 0, err
	}
	if len(password) > 72 || utf8.RuneCountInString(password) < 6 {
		return "", 0, ErrPhonePassword
	}
	if err := s.users.consumeRegistrationToken(ctx, "phone", phone, registrationToken); err != nil {
		return "", 0, err
	}
	return s.createPhoneAccount(ctx, phone, password, ip)
}

func (s *PhoneAuth) createPhoneAccount(ctx context.Context, phone, password, ip string) (string, int64, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", 0, err
	}
	s.users.runtimeMu.RLock()
	quota := s.users.defaultBindQuota
	s.users.runtimeMu.RUnlock()
	id, err := s.accounts.CreatePhoneUser(ctx, phone, string(hash), quota, canonicalIP(ip))
	if err != nil {
		return "", 0, err
	}
	jwt, err := s.users.issueJWT(id, 1)
	if err == nil && s.users.RecordActiveUser != nil {
		s.users.RecordActiveUser(id)
	}
	return jwt, id, err
}

func (s *PhoneAuth) Login(ctx context.Context, phone, password string, tok captcha.CaptchaToken) (string, int64, error) {
	phone, err := NormalizeMainlandPhone(phone)
	if err != nil {
		return "", 0, err
	}
	if err := s.verifyHuman(ctx, tok, false); err != nil {
		return "", 0, err
	}
	if err := s.codes.limitIP(ctx, "login", tok.UserIP, loginAttemptsPerIP, loginWindow); err != nil {
		return "", 0, err
	}
	if err := s.codes.limit(ctx, "login:phone:"+s.codes.digest(phone), loginAttemptsPerAccount, loginWindow); err != nil {
		return "", 0, err
	}
	if len(password) == 0 || len(password) > 72 {
		return "", 0, ErrInvalidCreds
	}
	user, err := s.accounts.PhoneUser(ctx, phone)
	if err != nil {
		return "", 0, err
	}
	hash := s.dummy
	if user != nil {
		hash = []byte(user.Password)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || user == nil {
		return "", 0, ErrInvalidCreds
	}
	if user.Status != 1 {
		return "", 0, ErrAccountDisabled
	}
	return s.users.finishLogin(ctx, user.ID, user.AuthRevision, tok.UserIP)
}

func (s *PhoneAuth) ResetPassword(ctx context.Context, phone, password, code, ip string) error {
	phone, err := NormalizeMainlandPhone(phone)
	if err != nil {
		return err
	}
	if err := s.consume(ctx, PhonePasswordReset, phone, password, code, ip); err != nil {
		return err
	}
	user, err := s.accounts.PhoneUser(ctx, phone)
	if err != nil {
		return err
	}
	if user == nil {
		return ErrAccountNotRegistered
	}
	if user.Status != 1 {
		return ErrAccountDisabled
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	updated, err := s.accounts.ResetPhoneUserPassword(ctx, user.ID, user.AuthRevision, string(hash))
	if err != nil {
		return err
	}
	if !updated {
		return ErrInvalidCode
	}
	return nil
}

func (s *PhoneAuth) consume(ctx context.Context, purpose PhoneCodePurpose, phone, password, code, ip string) error {
	if len(password) > 72 || utf8.RuneCountInString(password) < 6 {
		return ErrPhonePassword
	}
	return s.codes.Consume(ctx, purpose, phone, code, ip)
}

func (s *PhoneAuth) UpdateSendRateLimit(p sendlimit.Policy) { s.codes.policy.Store(&p) }

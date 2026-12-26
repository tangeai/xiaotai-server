package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"thing-connect/internal/captcha"
	"thing-connect/internal/logging"
)

// Only immutable, sanitized values cross the queue boundary.
type sendAudit struct {
	start                      time.Time
	requestID, ip, target      string
	channel, purpose, provider string
	human, rate                string
}

type sendAuditKey struct{}

func newSendAudit(ctx context.Context, ip, target, channel, purpose, provider string) sendAudit {
	return sendAudit{
		start: time.Now(), requestID: logging.RequestIDFrom(ctx), ip: canonicalIP(ip), target: target,
		channel: channel, purpose: purpose, provider: provider, human: "not_checked", rate: "not_checked",
	}
}

func (a sendAudit) log(delivery string) {
	if a.start.IsZero() {
		return
	}
	slog.Info("verification code",
		"service", "user-server", "channel", a.channel, "request_id", a.requestID,
		"client_ip", a.ip, "target", a.target, "purpose", a.purpose,
		"captcha_provider", a.provider, "captcha_outcome", a.human,
		"rate_limit_outcome", a.rate, "delivery_outcome", delivery,
		"duration_ms", time.Since(a.start).Milliseconds())
}

func checkResult(err error) string {
	switch {
	case err == nil:
		return "passed"
	case errors.Is(err, ErrRateLimit), errors.Is(err, ErrCaptchaFailed):
		return "rejected"
	default:
		return "error"
	}
}

func maskedEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || strings.Contains(domain, "@") {
		return "***"
	}
	r := []rune(local)
	if len(r) < 3 {
		return "***@" + domain
	}
	return string(r[0]) + "***" + string(r[len(r)-1]) + "@" + domain
}

func (s *UserService) admitEmail(ctx context.Context, email, ip, purpose string, tok captcha.CaptchaToken) (sendAudit, error) {
	verifier, _, _, _, policy := s.runtimeSnapshot()
	provider := "unavailable"
	if v, ok := verifier.(interface{ Provider() string }); ok {
		provider = v.Provider()
	}
	a := newSendAudit(ctx, ip, maskedEmail(email), "email", purpose, provider)
	err := verifyCaptcha(ctx, verifier, tok)
	a.human = checkResult(err)
	if err == nil {
		err = s.limitEmailCodeSend(ctx, email, ip, policy)
		a.rate = checkResult(err)
	}
	if err != nil {
		a.log("not_sent")
	}
	return a, err
}

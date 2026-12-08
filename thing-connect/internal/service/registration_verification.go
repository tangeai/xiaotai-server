package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

const registrationTokenTTL = 5 * time.Minute

// VerifyRegistrationEmail spends a registration code and authorizes one
// registration for the normalized email. It shares the per-email attempt
// budget with the legacy registration entry point.
func (s *UserService) VerifyRegistrationEmail(ctx context.Context, email, code, ip string) (string, error) {
	if !phoneCodePattern.MatchString(code) {
		return "", ErrInvalidCode
	}
	email = normalizeEmail(email)
	if err := s.consumeRegistrationEmailCode(ctx, email, code, ip); err != nil {
		return "", err
	}
	if err := s.ensureEmailAvailable(ctx, email); err != nil {
		return "", err
	}
	return s.issueRegistrationToken(ctx, "email", email)
}

func (s *UserService) consumeRegistrationEmailCode(ctx context.Context, email, code, ip string) error {
	clientIP := canonicalIP(ip)
	if clientIP == "" {
		return ErrRateLimit
	}
	_, _, cfg, _, _, _, _ := s.runtimeSnapshot()
	attempts, err := s.cache.IncrRateLimitAttempt(ctx, "registration:verify:ip:"+clientIP, cfg.CodeTTL)
	if err != nil {
		return fmt.Errorf("registration email verification IP rate limit: %w", err)
	}
	if attempts > 30 {
		return ErrRateLimit
	}
	consumed, exhausted, err := s.cache.ConsumeRegistrationEmailCode(ctx, email, code, 5)
	if err != nil {
		return fmt.Errorf("consume registration email code: %w", err)
	}
	if exhausted {
		return ErrRateLimit
	}
	if !consumed {
		return ErrInvalidCode
	}
	return nil
}

func (s *UserService) issueRegistrationToken(ctx context.Context, channel, target string) (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", fmt.Errorf("generate registration token: %w", err)
	}
	token := hex.EncodeToString(secret[:])
	if err := s.cache.SetRegistrationGrant(ctx, registrationGrantKey(channel, target, token), registrationTokenTTL); err != nil {
		return "", fmt.Errorf("store registration grant: %w", err)
	}
	return token, nil
}

func (s *UserService) consumeRegistrationToken(ctx context.Context, channel, target, token string) error {
	if len(token) != 64 {
		return ErrInvalidCode
	}
	if _, err := hex.DecodeString(token); err != nil {
		return ErrInvalidCode
	}
	consumed, err := s.cache.ConsumeRegistrationGrant(ctx, registrationGrantKey(channel, target, token))
	if err != nil {
		return fmt.Errorf("consume registration grant: %w", err)
	}
	if !consumed {
		return ErrInvalidCode
	}
	return nil
}

func registrationGrantKey(channel, target, token string) string {
	digest := sha256.Sum256([]byte(channel + "\x00" + target + "\x00" + token))
	return hex.EncodeToString(digest[:])
}

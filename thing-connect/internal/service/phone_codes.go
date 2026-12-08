package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"time"

	"thing-connect/internal/smslog"
)

type PhoneCodePurpose string

const (
	PhoneRegistration  PhoneCodePurpose = "registration"
	PhonePasswordReset PhoneCodePurpose = "password_reset"

	phoneCodeTTL        = 5 * time.Minute
	phoneCodeAttempts   = 5
	phoneSendWindow     = 15 * time.Minute
	phoneSendPerNumber  = 5
	phoneSendPerIP      = 20
	phoneVerifyPerIP    = 30
	phoneDeliveryLimit  = 10 * time.Second
	phoneReservationTTL = 30 * time.Second
)

var (
	canonicalPhonePattern = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)
	phoneCodePattern      = regexp.MustCompile(`^[0-9]{6}$`)
	ErrPhoneCodeDelivery  = errors.New("短信验证码发送失败")
	ErrPhoneCodeRejected  = errors.New("供应商拒绝短信验证码请求")
)

// PhoneCodeStore keeps code ownership, publication and consumption atomic across instances.
type PhoneCodeStore interface {
	AllowRequest(ctx context.Context, key string, maxRequests int, window time.Duration) (bool, error)
	AllowSend(ctx context.Context, phoneKey, ipKey string, numberLimit, ipLimit int, window, cooldown time.Duration) (bool, error)
	ReserveDelivery(ctx context.Context, key, delivery string, ttl time.Duration) (bool, error)
	PublishDelivery(ctx context.Context, key, delivery, digest string, attempts int, ttl time.Duration) (bool, error)
	ReleaseDelivery(ctx context.Context, key, delivery string) error
	ConsumeCode(ctx context.Context, key, digest string) (bool, error)
}

// PhoneCodeSender selects the template for purpose, honors cancellation and
// returns sanitized diagnostics for the submission attempt.
type PhoneCodeSender interface {
	SendPhoneCode(ctx context.Context, purpose PhoneCodePurpose, phone, code string) (smslog.ProviderResult, error)
}

// PhoneCodeRejection carries a safe, adapter-defined reason code.
type PhoneCodeRejection struct{ Reason string }

func (e *PhoneCodeRejection) Error() string { return ErrPhoneCodeRejected.Error() }
func (e *PhoneCodeRejection) Unwrap() error { return ErrPhoneCodeRejected }

type PhoneCodes struct {
	store PhoneCodeStore
	key   []byte
}

// NewPhoneCodes takes a shared secret so instances derive the same opaque
// phone identifiers and protect the small code space from offline guessing.
func NewPhoneCodes(store PhoneCodeStore, secret []byte) (*PhoneCodes, error) {
	if store == nil || len(secret) < 32 {
		return nil, errors.New("phone codes require a store and a shared secret of at least 32 bytes")
	}
	return &PhoneCodes{store: store, key: append([]byte(nil), secret...)}, nil
}

// AllowSend runs before enqueueing a public request, independent of account
// lookup and purpose. Both uses share the same send budget per phone and IP.
func (s *PhoneCodes) AllowSend(ctx context.Context, phone, clientIP string) error {
	if !canonicalPhonePattern.MatchString(phone) {
		return ErrInvalidCode
	}
	ip := canonicalIP(clientIP)
	if ip == "" {
		return ErrRateLimit
	}
	allowed, err := s.store.AllowSend(ctx, s.digest(phone), s.digest(ip), phoneSendPerNumber, phoneSendPerIP, phoneSendWindow, time.Minute)
	if err != nil {
		return fmt.Errorf("limit phone code send: %w", err)
	}
	if !allowed {
		return ErrRateLimit
	}
	return nil
}

// Deliver runs after request admission and any account eligibility checks.
// A pending delivery leaves the last usable code intact until the provider
// accepts the new one. An expired reservation can never publish a code.
func (s *PhoneCodes) Deliver(ctx context.Context, sender PhoneCodeSender, purpose PhoneCodePurpose, phone string) smslog.Outcome {
	if sender == nil || !validPhoneCodeTarget(purpose, phone) {
		return smslog.Outcome{Status: smslog.NotSent, Reason: "provider_unavailable"}
	}
	number, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return smslog.Outcome{Status: smslog.NotSent, Reason: "code_preparation_failed"}
	}
	var generation [16]byte
	if _, err := rand.Read(generation[:]); err != nil {
		return smslog.Outcome{Status: smslog.NotSent, Reason: "code_preparation_failed"}
	}
	delivery, key := hex.EncodeToString(generation[:]), s.challengeKey(purpose, phone)
	reserved, err := s.store.ReserveDelivery(ctx, key, delivery, phoneReservationTTL)
	if err != nil {
		return smslog.Outcome{Status: smslog.NotSent, Reason: "code_preparation_failed"}
	}
	if !reserved {
		return smslog.Outcome{Status: smslog.NotSent, Reason: "already_processing"}
	}

	deliveryCtx, cancel := context.WithTimeout(ctx, phoneDeliveryLimit)
	published := false
	defer func() {
		if !published {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cleanupCancel()
			// The reservation also expires if Redis is unavailable during cleanup.
			_ = s.store.ReleaseDelivery(cleanupCtx, key, delivery)
		}
	}()
	code := fmt.Sprintf("%06d", number.Int64())
	provider, err := sender.SendPhoneCode(deliveryCtx, purpose, phone, code)
	cancel()
	if err != nil {
		if errors.Is(err, ErrPhoneCodeRejected) {
			reason := "provider_rejected"
			var rejection *PhoneCodeRejection
			if errors.As(err, &rejection) {
				reason = rejection.Reason
			}
			return smslog.Outcome{Status: smslog.Rejected, Reason: reason, Provider: provider}
		}
		return smslog.Outcome{Status: smslog.Unconfirmed, Reason: "submission_unconfirmed", Provider: provider}
	}
	publishCtx, publishCancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer publishCancel()
	published, err = s.store.PublishDelivery(publishCtx, key, delivery, s.codeDigest(key, code), phoneCodeAttempts, phoneCodeTTL)
	if err != nil || !published {
		return smslog.Outcome{Status: smslog.Accepted, Reason: "code_unavailable", Provider: provider}
	}
	return smslog.Outcome{Status: smslog.Accepted, Provider: provider}
}

// Consume validates and spends a code in one store operation. Unsuccessful
// guesses reduce the remaining attempts without extending the expiration.
func (s *PhoneCodes) Consume(ctx context.Context, purpose PhoneCodePurpose, phone, code, clientIP string) error {
	if !validPhoneCodeTarget(purpose, phone) || !phoneCodePattern.MatchString(code) {
		return ErrInvalidCode
	}
	if err := s.limitIP(ctx, "verify", clientIP, phoneVerifyPerIP, phoneCodeTTL); err != nil {
		return err
	}
	key := s.challengeKey(purpose, phone)
	consumed, err := s.store.ConsumeCode(ctx, key, s.codeDigest(key, code))
	if err != nil {
		return fmt.Errorf("consume phone code: %w", err)
	}
	if !consumed {
		return ErrInvalidCode
	}
	return nil
}

func validPhoneCodeTarget(purpose PhoneCodePurpose, phone string) bool {
	return (purpose == PhoneRegistration || purpose == PhonePasswordReset) && canonicalPhonePattern.MatchString(phone)
}

func (s *PhoneCodes) limitIP(ctx context.Context, operation, ip string, maxRequests int, window time.Duration) error {
	canonical := canonicalIP(ip)
	if canonical == "" {
		return ErrRateLimit
	}
	return s.limit(ctx, operation+":ip:"+s.digest(canonical), maxRequests, window)
}

func (s *PhoneCodes) limit(ctx context.Context, key string, maxRequests int, window time.Duration) error {
	allowed, err := s.store.AllowRequest(ctx, key, maxRequests, window)
	if err != nil {
		return fmt.Errorf("limit phone code request: %w", err)
	}
	if !allowed {
		return ErrRateLimit
	}
	return nil
}

func (s *PhoneCodes) challengeKey(purpose PhoneCodePurpose, phone string) string {
	return string(purpose) + ":" + s.digest(phone)
}

func (s *PhoneCodes) codeDigest(challenge, code string) string {
	return s.digest(challenge + ":" + code)
}

func (s *PhoneCodes) digest(value string) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte("phone-auth:v1\x00" + value))
	return hex.EncodeToString(mac.Sum(nil))
}

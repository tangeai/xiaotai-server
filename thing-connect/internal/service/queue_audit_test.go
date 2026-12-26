package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"thing-connect/internal/captcha"
	"thing-connect/internal/logging"
	"thing-connect/internal/sendlimit"
	"thing-connect/internal/smslog"
)

type admissionStore struct{ PhoneCodeStore }

func (admissionStore) AllowSend(context.Context, string, string, sendlimit.Policy) (time.Duration, error) {
	return 0, nil
}

type admissionLog struct{ SMSDeliveryLog }

func (admissionLog) Start(context.Context, string, PhoneCodePurpose) (int64, error) { return 1, nil }
func (admissionLog) Finish(context.Context, int64, smslog.Outcome) error            { return nil }

func TestQueueAuditOutcomes(t *testing.T) {
	var output bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	defer slog.SetDefault(old)
	ctx := func(id string) context.Context { return logging.WithRequestID(context.Background(), id) }
	users := NewUserService(&fakeUserStore{}, newFakeCache(), &fakeCaptcha{}, &fakeMailer{}, "", DefaultServiceConfig())
	worker, cancel := context.WithCancel(context.Background())
	defer cancel()
	queue := newTestMailQueue(t, newMemoryMailGate(), func(c context.Context, email string) error {
		defer cancel()
		return users.DeliverPasswordResetCode(c, email)
	})
	queue.slots = make(chan struct{}, 1)
	users.SetPasswordResetEmailQueue(queue)
	send := func(id, email string) error {
		return users.SendPasswordResetCode(ctx(id), email, "192.0.2.1", captcha.CaptchaToken{})
	}
	if err := send("queued", "a@example.test"); err != nil {
		t.Fatal(err)
	}
	if err := send("duplicate", "a@example.test"); err != nil {
		t.Fatal(err)
	}
	if err := send("email-full", "b@example.test"); !errors.Is(err, ErrRateLimit) {
		t.Fatal(err)
	}
	queue.Run(worker)
	codes, err := NewPhoneCodes(admissionStore{}, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	phone := PhoneAuth{codes: codes, log: admissionLog{}, sender: noSMS{}, verifier: &fakeCaptcha{}, webID: "fixture", slots: make(chan struct{}, 1), stopping: true}
	request := func(id string) error {
		return phone.RequestCode(ctx(id), PhoneRegistration, "19900000128", captcha.CaptchaToken{Provider: "yidun", Token: "fixture", UserIP: "192.0.2.2", Metadata: map[string]string{"captcha_id": "fixture"}})
	}
	if err := request("sms-stop"); !errors.Is(err, ErrPhoneAuthUnavailable) {
		t.Fatal(err)
	}
	phone.slots <- struct{}{}
	if err := request("sms-full"); !errors.Is(err, ErrRateLimit) {
		t.Fatal(err)
	}
	got := map[string][]string{}
	decoder := json.NewDecoder(&output)
	for decoder.More() {
		var entry struct {
			ID      string `json:"request_id"`
			Outcome string `json:"delivery_outcome"`
		}
		if err := decoder.Decode(&entry); err != nil {
			t.Fatal(err)
		}
		if entry.Outcome != "" {
			got[entry.ID] = append(got[entry.ID], entry.Outcome)
		}
	}
	want := map[string][]string{"queued": {"queued", "skipped"}, "duplicate": {"skipped"}, "email-full": {"not_sent"}, "sms-stop": {"not_sent"}, "sms-full": {"not_sent"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("audit outcomes %v, want %v", got, want)
	}
}

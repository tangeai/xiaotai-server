package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"thing-connect/internal/model"
	"thing-connect/internal/smslog"
)

type brokenResetAccounts struct {
	*fakeUserStore
	PhoneUserStore
}

func (brokenResetAccounts) GetUserByEmail(context.Context, string) (*model.User, error) {
	return nil, errors.New("private database failure")
}
func (brokenResetAccounts) PhoneUser(context.Context, string) (*PhoneUser, error) {
	return nil, errors.New("private database failure")
}

type noSMS struct{}

func (noSMS) SendPhoneCode(context.Context, PhoneCodePurpose, string, string) (smslog.ProviderResult, error) {
	panic("unexpected delivery")
}
func TestResetLookupFailure(t *testing.T) {
	ctx := context.Background()
	accounts := brokenResetAccounts{fakeUserStore: &fakeUserStore{}}
	mail := &fakeMailer{}
	users := NewUserService(accounts, newFakeCache(), &fakeCaptcha{}, mail, "", DefaultServiceConfig())
	if err := users.DeliverPasswordResetCode(ctx, "test@example.test"); err == nil || len(mail.sent) != 0 {
		t.Fatal("email lookup failure")
	}
	auth := PhoneAuth{accounts: accounts, verifier: &fakeCaptcha{}, sender: noSMS{}}
	result := auth.deliver(ctx, &phoneCodeJob{purpose: PhonePasswordReset, phone: "+8619900000127", queued: time.Now()})
	if result.Status != smslog.NotSent || result.Reason != "account_lookup_failed" {
		t.Fatal(result)
	}
}

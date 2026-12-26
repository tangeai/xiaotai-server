package yidun

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yidun/yidun-golang-sdk/yidun/service/captcha"

	basecaptcha "thing-connect/internal/captcha"
)

type fakeClient struct {
	request *captcha.CaptchaVerifyRequest
	code    int
	result  bool
	err     error
}

func (f *fakeClient) Verify(request *captcha.CaptchaVerifyRequest) (*captcha.CaptchaVerifyResponse, error) {
	f.request = request
	return &captcha.CaptchaVerifyResponse{Error: &f.code, Result: &f.result}, f.err
}

func TestVerifierMapsTokenAndResult(t *testing.T) {
	client := &fakeClient{result: true}
	v := &verifier{client: client}
	err := v.Verify(context.Background(), basecaptcha.CaptchaToken{CaptchaID: "web", Token: "ticket", User: "user-1", UserIP: "192.0.2.1", UserUA: "test-agent"})
	if err != nil {
		t.Fatal(err)
	}
	if client.request == nil || client.request.CaptchaId == nil || *client.request.CaptchaId != "web" || client.request.Validate == nil || *client.request.Validate != "ticket" {
		t.Fatalf("unexpected request: %#v", client.request)
	}
	if *client.request.ClientIp != "192.0.2.1" || *client.request.ClientUa != "test-agent" {
		t.Fatal("missing client context")
	}
	cfg := profile("fixture", "fixture").HttpClientConfig
	if cfg.SocketTimeoutMillis != 5000 || cfg.ConnectionTimeoutMs != 5000 || cfg.ResponseTimeoutMs != 5000 {
		t.Fatal("unexpected timeout")
	}
	client.result = false
	if err := v.Verify(context.Background(), basecaptcha.CaptchaToken{CaptchaID: "web", Token: "ticket"}); !errors.Is(err, basecaptcha.ErrVerifyFailed) {
		t.Fatalf("failure result returned %v", err)
	}
	client.code = captcha.SIGNATURE_ERROR
	if err := v.Verify(context.Background(), basecaptcha.CaptchaToken{CaptchaID: "web", Token: "ticket"}); err == nil || errors.Is(err, basecaptcha.ErrVerifyFailed) {
		t.Fatalf("provider error returned %v", err)
	}
}

func TestOfflineClientContext(t *testing.T) {
	c := &fakeClient{result: true}
	v := &verifier{client: c}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tok := basecaptcha.CaptchaToken{CaptchaID: "fixture", Token: "proof"}
	if !errors.Is(v.Verify(ctx, tok), context.Canceled) || c.request != nil {
		t.Fatal("called after cancellation")
	}
	if err := v.Verify(context.Background(), tok); err != nil || c.request.ClientUa != nil || c.request.ClientIp != nil {
		t.Fatal("empty client fields sent")
	}
	tok.UserUA = "agent\r\n" + strings.Repeat("x", 1500)
	if err := v.Verify(context.Background(), tok); err != nil || len(*c.request.ClientUa) > 1024 || strings.ContainsAny(*c.request.ClientUa, "\r\n") {
		t.Fatal("invalid user agent")
	}
}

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

func TestClientIPForwarding(t *testing.T) {
	for _, tc := range []struct{ ip, want string }{
		{"8.8.8.8", "8.8.8.8"}, {"2606:4700:4700:0:0:0:0:1111", "2606:4700:4700::1111"},
		{"::ffff:8.8.4.4", "8.8.4.4"}, {"::ffff:10.1.2.3", ""}, {"::ffff:192.168.1.2", ""},
		{"::ffff:127.0.0.1", ""}, {"::ffff:169.254.1.1", ""},
		{"::ffff:0.0.0.0", ""}, {"::ffff:224.0.0.1", ""},
		{"127.0.0.1", ""}, {"::1", ""}, {"10.0.0.1", ""}, {"172.16.0.1", ""}, {"192.168.0.1", ""},
		{"fc00::1", ""}, {"fd12::1", ""}, {"169.254.1.1", ""}, {"fe80::1", ""}, {"0.0.0.0", ""}, {"::", ""},
		{"224.0.0.1", ""}, {"ff02::1", ""}, {"invalid", ""}, {"", ""},
	} {
		t.Run(tc.ip, func(t *testing.T) {
			c := &fakeClient{result: true}
			v := verifier{client: c}
			err := v.Verify(context.Background(), basecaptcha.CaptchaToken{CaptchaID: "web", Token: "fixture", UserIP: tc.ip, UserUA: "offline"})
			if err != nil || c.request == nil || c.request.ClientUa == nil || *c.request.ClientUa != "offline" {
				t.Fatalf("%q: missing request or UA: %v", tc.ip, err)
			}
			got := c.request.ClientIp
			if tc.want == "" && got != nil || tc.want != "" && (got == nil || *got != tc.want) {
				t.Errorf("incorrect client IP handling for %q", tc.ip)
			}
		})
	}
}

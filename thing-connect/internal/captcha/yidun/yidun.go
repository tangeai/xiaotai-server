package yidun

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"unicode"

	"github.com/yidun/yidun-golang-sdk/yidun/core/auth"
	"github.com/yidun/yidun-golang-sdk/yidun/core/client"
	captchasdk "github.com/yidun/yidun-golang-sdk/yidun/service/captcha"

	"thing-connect/internal/captcha"
)

type verifyClient interface {
	Verify(*captchasdk.CaptchaVerifyRequest) (*captchasdk.CaptchaVerifyResponse, error)
}

type verifier struct{ client verifyClient }

// New returns a captcha.Verifier backed by 网易易盾.
func New(secretID, secretKey string) captcha.Verifier {
	return &verifier{
		client: captchasdk.NewCaptchaVerifyClient(profile(secretID, secretKey)),
	}
}

func (v *verifier) Verify(ctx context.Context, token captcha.CaptchaToken) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	validate := token.Validate
	if token.Token != "" {
		validate = token.Token
	}
	captchaID := token.CaptchaID
	if id := token.Metadata["captcha_id"]; id != "" {
		captchaID = id
	}
	if captchaID == "" || validate == "" {
		return captcha.ErrVerifyFailed
	}
	req := captchasdk.NewCaptchaVerifyRequest()
	req.SetCaptchaId(captchaID).
		SetValidate(validate).
		SetUser(token.User)

	if ip, err := netip.ParseAddr(token.UserIP); err == nil {
		ip = ip.Unmap()
		if ip.IsGlobalUnicast() && !ip.IsPrivate() {
			req.SetClientIp(ip.String())
		}
	}
	ua := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, token.UserUA)
	if len(ua) > 1024 {
		ua = strings.ToValidUTF8(ua[:1024], "")
	}
	if ua != "" {
		req.SetClientUa(ua)
	}
	resp, err := v.client.Verify(req)
	if err != nil {
		return fmt.Errorf("yidun.Verify: %w", err)
	}
	if resp == nil || resp.Error == nil {
		return fmt.Errorf("yidun.Verify: missing response status")
	}
	if *resp.Error != 0 {
		slog.WarnContext(ctx, "yidun verification request rejected", "provider_code", *resp.Error)
		return fmt.Errorf("yidun.Verify: provider rejected verification request")
	}
	if resp.Result == nil {
		return fmt.Errorf("yidun.Verify: missing verification result")
	}
	if !*resp.Result {
		return captcha.ErrVerifyFailed
	}
	return nil
}

func profile(id, key string) *client.ClientProfile {
	p := client.NewClientProfile(auth.NewCredentials(id, key))

	p.HttpClientConfig.SocketTimeoutMillis = 5000
	p.HttpClientConfig.ConnectionTimeoutMs = 5000
	p.HttpClientConfig.ResponseTimeoutMs = 5000
	return p
}

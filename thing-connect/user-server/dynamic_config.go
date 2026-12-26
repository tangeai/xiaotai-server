package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	captchapkg "thing-connect/internal/captcha"
	"thing-connect/internal/captcha/registry"
	"thing-connect/internal/config"
	"thing-connect/internal/dynamicconfig"
	mailerpkg "thing-connect/internal/mailer"
	smtpmailer "thing-connect/internal/mailer/smtp"
	"thing-connect/internal/sendlimit"
	"thing-connect/internal/service"
	alisms "thing-connect/internal/sms/aliyun"
	usrhandler "thing-connect/user-server/handler"
)

func userDynamicConfig(client *dynamicconfig.Client, fallbackTiRTC config.TirtcCfg, users *service.UserService, binds *service.BindService, phone *service.PhoneAuth) (*dynamicconfig.Client, []dynamicconfig.Ref, error) {
	if client == nil {
		return nil, nil, errors.New("dynamic config client is unavailable")
	}
	refs := []dynamicconfig.Ref{
		{Namespace: "user-server", Key: alisms.ConfigKey, Fallback: json.RawMessage(alisms.DefaultConfig), Apply: func(snapshot dynamicconfig.Snapshot) error {
			value, err := alisms.ParseConfig(snapshot.Value)
			if err != nil || !value.Enabled {
				phone.UpdateSender(nil)
				return err
			}
			sender, err := alisms.NewSender(value, snapshot.Secrets)
			phone.UpdateSender(sender)
			return err
		}},
		{Namespace: "user-server", Key: "smtp", Apply: func(snapshot dynamicconfig.Snapshot) error {
			var value struct {
				Enabled  bool   `json:"enabled"`
				Host     string `json:"host"`
				Port     int    `json:"port"`
				TLSMode  string `json:"tls_mode"`
				Username string `json:"username"`
				From     string `json:"from"`
			}
			var secrets struct {
				Password string `json:"password"`
			}
			if err := json.Unmarshal(snapshot.Value, &value); err != nil {
				users.UpdateMailer(mailerpkg.DisabledMailer{})
				return errors.New("invalid smtp configuration")
			}
			if value.Enabled && (json.Unmarshal(snapshot.Secrets, &secrets) != nil ||
				strings.TrimSpace(secrets.Password) == "" || strings.TrimSpace(value.Host) == "" ||
				value.Port <= 0 || value.Port > 65535 || strings.TrimSpace(value.From) == "" ||
				(value.TLSMode != "auto" && value.TLSMode != "implicit_tls" && value.TLSMode != "starttls")) {
				users.UpdateMailer(mailerpkg.DisabledMailer{})
				return errors.New("incomplete smtp configuration")
			}
			var active mailerpkg.Mailer = mailerpkg.DisabledMailer{}
			if value.Enabled {
				active = smtpmailer.New(smtpmailer.Config{Host: value.Host, Port: value.Port, TLSMode: value.TLSMode, Username: value.Username, Password: secrets.Password, From: value.From})
			}
			users.UpdateMailer(active)
			return nil
		}},
		{Namespace: "user-server", Key: "captcha", KeepOnPollFailure: users.CaptchaEnforced, OnUnavailable: func() { disableCaptcha(users, phone) }, Apply: func(snapshot dynamicconfig.Snapshot) (result error) {
			defer func() {
				if result != nil {
					disableCaptcha(users, phone)
				}
			}()
			var value struct {
				Enabled      *bool             `json:"enabled"`
				Provider     string            `json:"provider"`
				CaptchaID    string            `json:"captcha_id"`
				PublicConfig map[string]string `json:"public_config"`
			}
			var secrets struct {
				SecretID             string `json:"secret_id"`
				SecretKey            string `json:"secret_key"`
				AppSecretKey         string `json:"app_secret_key"`
				MiniProgramSecretKey string `json:"mini_program_secret_key"`
			}
			if err := json.Unmarshal(snapshot.Value, &value); err != nil {
				return err
			}
			if value.Enabled == nil {
				return errors.New("captcha enabled flag required")
			}
			value.CaptchaID = strings.TrimSpace(value.CaptchaID)
			if id, ok := value.PublicConfig["mini_program_captcha_id"]; ok {
				value.PublicConfig["mini_program_captcha_id"] = strings.TrimSpace(id)
			}
			var verifier captchapkg.Verifier
			if *value.Enabled {
				if err := json.Unmarshal(snapshot.Secrets, &secrets); err != nil {
					return err
				}
				created, err := registry.New(value.Provider, registry.Config{CaptchaID: value.CaptchaID, SecretID: secrets.SecretID, SecretKey: secrets.SecretKey, AppSecretKey: secrets.AppSecretKey, MiniProgramSecretKey: secrets.MiniProgramSecretKey, PublicConfig: value.PublicConfig})
				if err != nil {
					return err
				}
				verifier = created
				users.UpdateCaptcha(verifier)
			} else {
				users.DisableLoginCaptcha()
			}
			if *value.Enabled && strings.EqualFold(strings.TrimSpace(value.Provider), "yidun") {
				phone.UpdateCaptcha(verifier, value.CaptchaID, value.PublicConfig["mini_program_captcha_id"])
			} else {
				phone.UpdateCaptcha(nil, "", "")
			}
			usrhandler.SetCaptchaConfig(usrhandler.CaptchaConfig{Provider: value.Provider, Enabled: *value.Enabled, CaptchaID: value.CaptchaID, PublicConfig: value.PublicConfig})
			return nil
		}},
		{Namespace: "user-server", Key: "email.code_ttl", Apply: func(snapshot dynamicconfig.Snapshot) error {
			var value struct {
				Duration string `json:"duration"`
			}
			if json.Unmarshal(snapshot.Value, &value) != nil {
				return errors.New("invalid email TTL")
			}
			duration, err := time.ParseDuration(value.Duration)
			if err != nil {
				return err
			}
			users.UpdateEmailCodeTTL(duration)
			return nil
		}},
		{Namespace: "user-server", Key: "email.send_rate_limit", Apply: func(snapshot dynamicconfig.Snapshot) error {
			p, err := sendlimit.Email(snapshot.Value)
			if err == nil {
				users.UpdateEmailRateLimit(p)
			}
			return err
		}},
		{Namespace: "user-server", Key: "sms.send_rate_limit", Fallback: json.RawMessage(sendlimit.SMSDefault), Apply: func(snapshot dynamicconfig.Snapshot) error {
			p, err := sendlimit.SMS(snapshot.Value)
			if err == nil {
				phone.UpdateSendRateLimit(p)
			}
			return err
		}},
		{Namespace: "user-server", Key: "email.template.registration_code", Apply: applyEmailTemplate(users, "registration")},
		{Namespace: "user-server", Key: "email.template.password_reset_code", Apply: applyEmailTemplate(users, "password_reset")},
		{Namespace: "user-server", Key: "user.token_policy", Apply: func(snapshot dynamicconfig.Snapshot) error {
			var value struct {
				TokenExpiry string `json:"token_expiry"`
			}
			if err := json.Unmarshal(snapshot.Value, &value); err != nil {
				return err
			}
			duration, err := time.ParseDuration(value.TokenExpiry)
			if err != nil {
				return err
			}
			users.UpdateTokenTTL(duration)
			return nil
		}},
		{Namespace: "user-server", Key: "user.default_bind_quota", Apply: func(snapshot dynamicconfig.Snapshot) error {
			var value struct {
				Quota int `json:"quota"`
			}
			if err := json.Unmarshal(snapshot.Value, &value); err != nil {
				return err
			}
			users.UpdateDefaultBindQuota(value.Quota)
			return nil
		}},
		{Namespace: "user-server", Key: "mqtt.ack_policy", Apply: func(snapshot dynamicconfig.Snapshot) error {
			var value struct {
				Timeout string `json:"timeout"`
			}
			if err := json.Unmarshal(snapshot.Value, &value); err != nil {
				return err
			}
			duration, err := time.ParseDuration(value.Timeout)
			if err != nil {
				return err
			}
			current := binds.Config()
			current.MQTTACKTimeout = duration
			binds.UpdateConfig(current)
			return nil
		}},
		{Namespace: "common", Key: "tirtc", Reload: "restart", Apply: func(snapshot dynamicconfig.Snapshot) error {
			resolved, err := dynamicconfig.ResolveTiRTC(snapshot, fallbackTiRTC)
			if err != nil {
				return err
			}
			usrhandler.SetTirtcCredentials(resolved.AppID, resolved.AccessKeyID, resolved.SecretKeyID, resolved.Endpoint)
			return nil
		}},
	}
	return client, refs, nil
}

func applyEmailTemplate(users *service.UserService, key string) func(dynamicconfig.Snapshot) error {
	return func(snapshot dynamicconfig.Snapshot) error {
		var value struct {
			Enabled  bool   `json:"enabled"`
			Subject  string `json:"subject"`
			HTMLBody string `json:"html_body"`
			TextBody string `json:"text_body"`
		}
		if err := json.Unmarshal(snapshot.Value, &value); err != nil {
			return err
		}
		users.UpdateEmailTemplate(key, service.EmailTemplate{Enabled: value.Enabled, Subject: value.Subject, HTMLBody: value.HTMLBody, TextBody: value.TextBody})
		return nil
	}
}

func disableCaptcha(users *service.UserService, phone *service.PhoneAuth) {
	users.UpdateCaptcha(nil)
	phone.UpdateCaptcha(nil, "", "")
	usrhandler.SetCaptchaConfig(usrhandler.CaptchaConfig{})
}

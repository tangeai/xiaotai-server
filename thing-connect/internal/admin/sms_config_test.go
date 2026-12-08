package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	alisms "thing-connect/internal/sms/aliyun"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestSMSConfigRequiresCaptchaAndUsesWriteOnlyCredentials(t *testing.T) {
	ctx := context.Background()
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	cipher, err := NewCipher("fixture", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	s := NewConfigService(db, DefaultConfigRegistry(), cipher)
	if value, secret, revision, err := s.Resolved(ctx, "user-server", alisms.ConfigKey, "global", ""); err != nil || string(value) != alisms.DefaultConfig || len(secret) != 0 || revision != 0 {
		t.Fatal("expected disabled defaults", err)
	}
	const enabled = `{"enabled":true,"sign_name":"测试签名","registration_template":"SMS_1000","reset_template":"SMS_2000","code_parameter":"code"}`
	const credential = `{"access_key_id":"fixture-sms-id","access_key_secret":"fixture-sms-key"}`
	input := ConfigWrite{Namespace: "user-server", ConfigKey: alisms.ConfigKey, ScopeType: "global", Status: 1,
		Value: json.RawMessage(enabled), Secrets: json.RawMessage(credential), SecretsProvided: true,
		Actor: AccessIdentity{UserID: 1}, Reason: "test SMS config"}
	if _, err := s.Put(ctx, input); err == nil {
		t.Fatal("enabled SMS before captcha was configured")
	}
	captchaInput := ConfigWrite{Namespace: "user-server", ConfigKey: "captcha", ScopeType: "global", Status: 1,
		Value:   json.RawMessage(`{"enabled":true,"provider":"yidun","captcha_id":"fixture-web","public_config":{"mini_program_captcha_id":"fixture-mini"}}`),
		Secrets: json.RawMessage(`{"secret_id":"fixture-captcha-id","secret_key":"fixture-captcha-key"}`), SecretsProvided: true,
		Actor: AccessIdentity{UserID: 1}, Reason: "test SMS prerequisites"}
	clear := func(id int64) {
		_, _ = db.Exec("DELETE FROM config_publish_outbox WHERE config_entry_id=?", id)
		_, _ = db.Exec("DELETE FROM config_entries WHERE id=?", id)
	}
	captchaEntry, err := s.Put(ctx, captchaInput)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(captchaEntry.ID)
	missing := input
	missing.SecretsProvided, missing.Secrets = false, nil
	if _, err := s.Put(ctx, missing); err == nil {
		t.Fatal("enabled SMS without credentials")
	}
	entry, err := s.Put(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(entry.ID)
	var stored string
	if err := db.Get(&stored, `SELECT secret_value FROM config_entries WHERE id=?`, entry.ID); err != nil || !strings.Contains(stored, "ciphertext") || strings.Contains(stored, "fixture-sms") {
		t.Fatal("SMS credentials were not encrypted at rest", err)
	}
	if err := s.PopulateSecrets(ctx, &entry); err != nil || len(entry.Secrets) != 0 || !entry.SecretConfigured {
		t.Fatal("SMS credentials were exposed in admin read model", err)
	}
	missing.ExpectedRevision = entry.Revision
	if _, err := s.Put(ctx, missing); err != nil {
		t.Fatal("enable with retained SMS credentials failed", err)
	}
	if _, secret, revision, err := s.Resolved(ctx, "user-server", alisms.ConfigKey, "global", ""); err != nil || string(secret) != credential || revision != 2 {
		t.Fatal("runtime SMS config did not resolve after update", err)
	}
	disableCaptcha := captchaInput
	disableCaptcha.ExpectedRevision = captchaEntry.Revision
	disableCaptcha.Value = json.RawMessage(`{"enabled":false,"provider":"yidun"}`)
	disableCaptcha.SecretsProvided, disableCaptcha.Secrets = false, nil
	if _, err := s.Put(ctx, disableCaptcha); err == nil || !strings.Contains(err.Error(), "请先停用阿里云短信") {
		t.Fatalf("disabled captcha while SMS was enabled: %v", err)
	}
	disableSMS := missing
	disableSMS.ExpectedRevision = 2
	disableSMS.Value = json.RawMessage(alisms.DefaultConfig)
	if _, err := s.Put(ctx, disableSMS); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(ctx, disableCaptcha); err != nil {
		t.Fatalf("disable captcha after SMS: %v", err)
	}

}

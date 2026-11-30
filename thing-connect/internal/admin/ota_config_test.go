package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestOTAStorageProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || strings.TrimRight(r.URL.Path, "/") != "/firmwares" || r.FormValue("key") != "ota/.upload-check" || r.FormValue("x-amz-signature") == "" {
			t.Errorf("unexpected probe %s %s", r.Method, r.URL.Path)
		}

	}))
	defer server.Close()
	cfg := defaultOTAConfig()
	cfg.Enabled = true
	cfg.Endpoint = server.URL
	cfg.PathStyle = true
	cfg.Bucket = "firmwares"
	cfg.AccessID = "example"
	cfg.PublicURL = "https://cdn.example.com"
	raw, _ := json.Marshal(cfg)
	tester := NewConfigTester(NewConfigService(nil, DefaultConfigRegistry(), nil), nil)
	input := ConfigTestInput{Namespace: "system", ConfigKey: "ota.storage", Value: raw, Secrets: json.RawMessage(`{"access_key_secret":"example"}`), SecretsProvided: true}
	if _, _, err := tester.Test(context.Background(), input); err == nil {
		t.Fatal("unexpected access to unconfigured local endpoint")
	}
	tester.SetOTAProbeStorage(cfg)
	_, supported, err := tester.Test(context.Background(), input)
	if !supported || err != nil {
		t.Fatal(supported, err)
	}
}

func TestOTASecretAtRestAndReadModel(t *testing.T) {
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
	ctx := context.Background()
	q := ConfigWrite{Namespace: "system", ConfigKey: "ota.storage", ScopeType: "global", Value: json.RawMessage(otaDefaults), Secrets: json.RawMessage(`{"access_key_secret":"unpublished-fixture-key"}`), SecretsProvided: true, Status: 1, Actor: AccessIdentity{UserID: 1}, Reason: "test OTA config"}
	entry, err := s.Put(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM config_entries WHERE id=?", entry.ID)
	defer db.Exec("DELETE FROM config_publish_outbox WHERE config_entry_id=?", entry.ID)
	var stored string
	if err = db.Get(&stored, "SELECT secret_value FROM config_entries WHERE id=?", entry.ID); err != nil || strings.Contains(stored, "fixture-key") || !strings.Contains(stored, "ciphertext") {
		t.Fatal("credential not encrypted", err)
	}
	if err = s.PopulateSecrets(ctx, &entry); err != nil || len(entry.Secrets) != 0 || !entry.SecretConfigured {
		t.Fatal("credential exposed", err)
	}
	_, resolved, rev, err := s.Resolved(ctx, q.Namespace, q.ConfigKey, "global", "")
	if err != nil || rev != 1 || !strings.Contains(string(resolved), "unpublished-fixture-key") {
		t.Fatal("runtime credential unavailable", err)
	}
	q.SecretsProvided = false
	q.Secrets = nil
	q.ExpectedRevision = 1
	if _, err = s.Put(ctx, q); err != nil {
		t.Fatal("retaining credentials", err)
	}
}

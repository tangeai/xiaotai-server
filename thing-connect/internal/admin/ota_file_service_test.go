package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"thing-connect/internal/ota"
)

func TestOTAFiles(t *testing.T) {
	cfg := defaultOTAConfig()
	files, err := NewOTAFiles(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = files.current.Load().Save(context.Background(), "a.bin", strings.NewReader("abc")); !errors.Is(err, ErrOTAStorageDisabled) {
		t.Fatal(err)
	}
	digest := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	prefix := "OTA/100% verified"
	key := "/firmwares/" + prefix + "/" + digest + ".bin"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.Path != key || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("ETag", `"firmware"`)
	}))
	defer server.Close()
	cfg.Prefix = prefix
	cfg.Endpoint = server.URL
	cfg.PathStyle = true
	cfg.Enabled = true
	cfg.AccessID = "example"
	cfg.Secret = "test-only"
	cfg.Bucket = "firmwares"
	cfg.PublicURL = "https://cdn.example.com"
	cfg.Max = 1 << 20
	b, err := newOTABucket(cfg)
	if err != nil {
		t.Fatal(err)
	}
	result, err := b.Save(context.Background(), "A.BIN", strings.NewReader("abc"))
	if err != nil || result.Size != 3 || result.URL != cfg.PublicURL+"/OTA/100%25%20verified/"+digest+".bin" || result.SHA256 != digest {
		t.Fatalf("upload %+v %v", result, err)
	}
	for _, test := range []struct{ name, body string }{{"bad.exe", "abc"}, {"big.img", strings.Repeat("a", 1<<20+1)}} {
		if _, err = b.Save(context.Background(), test.name, strings.NewReader(test.body)); !errors.Is(err, ota.ErrInvalid) {
			t.Fatal(err)
		}
	}
}

func TestOTAFallbackRequiresConfirmedUnpublishedConfiguration(t *testing.T) {
	cfg := defaultOTAConfig()
	cfg.Enabled = true
	cfg.Endpoint = "https://storage.example.com"
	cfg.Bucket = "firmwares"
	cfg.AccessID = "example"
	cfg.Secret = "test-only"
	cfg.PublicURL = "https://cdn.example.com"
	files, err := NewOTAFiles(cfg)
	if err != nil {
		t.Fatal(err)
	}
	assertState := func(enabled bool, revision int64) {
		t.Helper()
		bucket := files.current.Load()
		if bucket.cfg.Enabled != enabled || bucket.revision != revision {
			t.Fatalf("enabled=%v revision=%d", bucket.cfg.Enabled, bucket.revision)
		}
	}
	assertState(false, -1)
	if err := files.Apply([]byte("invalid"), nil, 3); err == nil {
		t.Fatal("accepted invalid publication")
	}
	assertState(false, -1)
	if err := files.Apply(nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	assertState(true, 0)
	if err := files.Apply([]byte(otaDefaults), nil, 1); err != nil {
		t.Fatal(err)
	}
	assertState(false, 1)
	if err := files.Apply(nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	assertState(false, 1)
}

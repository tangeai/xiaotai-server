package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"regexp"
	"strings"
	"testing"
	"time"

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
	var uploadedPath string
	pattern := regexp.MustCompile(`^/firmwares/OTA/100% verified/[0-9a-f-]{36}/A_[0-9]{14}\.BIN$`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploadedPath = r.URL.Path
		if r.Method != "PUT" || !pattern.MatchString(uploadedPath) || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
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
	if err != nil || result.Size != 3 || result.URL != cfg.PublicURL+(&url.URL{Path: strings.TrimPrefix(uploadedPath, "/firmwares")}).EscapedPath() || result.SHA256 != digest {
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

func TestOSSBrowserUploadPolicy(t *testing.T) {
	cfg := defaultOTAConfig()
	cfg.Enabled = true
	cfg.Endpoint = "https://oss-cn-shenzhen.aliyuncs.com"
	cfg.Region = "cn-shenzhen"
	cfg.Bucket = "firmwares"
	cfg.Prefix = "xiaotai/firmware/"
	cfg.PublicURL = "http://download.example.test"
	cfg.AccessID = "test-access"
	cfg.Secret = "test-secret"
	files, err := NewOTAFiles(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = files.Apply(nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	b := files.current.Load()
	digest := strings.Repeat("a", 64)
	form, err := b.prepare(context.Background(), "../../firmware.BIN", 3, digest)
	if err != nil {
		t.Fatal(err)
	}
	key := form.Fields["key"]
	if form.Action != "https://firmwares.oss-cn-shenzhen.aliyuncs.com" || files.UploadOrigin() != form.Action || !strings.HasPrefix(key, cfg.Prefix) || !regexp.MustCompile(`^firmware_[0-9]{14}\.BIN$`).MatchString(path.Base(key)) || strings.Contains(key, "..") || form.DownloadURL != cfg.PublicURL+"/"+key {
		t.Fatal(form.Action, key, form.DownloadURL)
	}
	raw, err := base64.StdEncoding.DecodeString(form.Fields["policy"])
	if err != nil {
		t.Fatal(err)
	}
	var policy struct {
		Expiration time.Time
		Conditions []json.RawMessage
	}
	if err = json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	remaining := time.Until(policy.Expiration)
	if remaining < 9*time.Minute || remaining > 10*time.Minute {
		t.Fatal(remaining)
	}
	for _, condition := range []string{`{"bucket":"firmwares"}`, `{"key":"` + key + `"}`, `["content-length-range",3,3]`, `{"x-oss-forbid-overwrite":"true"}`} {
		if !strings.Contains(string(raw), condition) {
			t.Fatalf("policy missing %s", condition)
		}
	}
	if len(form.Fields["x-oss-signature"]) != 64 || !strings.HasSuffix(form.Fields["x-oss-credential"], "/cn-shenzhen/oss/aliyun_v4_request") {
		t.Fatal("missing V4 signature")
	}
	for _, tc := range []struct {
		name string
		size int64
		sha  string
	}{{"a.bin", 0, digest}, {"a.bin", cfg.Max + 1, digest}, {"a.exe", 1, digest}, {"a.bin", 1, "bad"}} {
		if _, err = b.prepare(context.Background(), tc.name, tc.size, tc.sha); !errors.Is(err, ota.ErrInvalid) {
			t.Fatal(tc, err)
		}
	}
}

func TestFirmwareUploadNames(t *testing.T) {
	b := otaBucket{cfg: OTAStorageConfig{Prefix: "xiaotai/firmware", PublicURL: "http://cdn.test"}}
	now := time.Date(2026, 12, 2, 1, 23, 45, 0, time.UTC)
	name := `C:\fakepath\小钛 2.0+build.110.BIN`
	first, download, err := b.uploadTarget(name, now)
	second, _, secondErr := b.uploadTarget(name, now)
	u, parseErr := url.Parse(download)
	if err != nil || secondErr != nil || parseErr != nil || u.Path != "/"+first || path.Base(first) != "小钛 2.0+build.110_20261202012345.BIN" || first == second || path.Base(first) != path.Base(second) {
		t.Fatal(first, second, download, err, secondErr, parseErr)
	}
	for _, bad := range []string{".bin", "x\n.bin", "${filename}.bin", "x.zip", strings.Repeat("a", 1024) + ".bin"} {
		if _, _, err := b.uploadTarget(bad, now); !errors.Is(err, ota.ErrInvalid) {
			t.Errorf("accepted %q", bad)
		}
	}
}

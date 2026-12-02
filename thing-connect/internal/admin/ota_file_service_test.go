package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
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
	pattern := regexp.MustCompile(`^/firmwares/OTA/100% verified/[0-9]{8}/A_[0-9]{6}\.BIN$`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploadedPath = r.URL.Path
		if r.Method != "PUT" || r.Header.Get("If-None-Match") != "*" || !pattern.MatchString(uploadedPath) || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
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
	form, err := b.prepare(context.Background(), "../../firmware+110.BIN", 3, digest, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	key := form.Fields["key"]
	if form.Action != "https://firmwares.oss-cn-shenzhen.aliyuncs.com" || files.UploadOrigin() != form.Action || !strings.HasPrefix(key, cfg.Prefix) || !regexp.MustCompile(`^firmware\+110_[0-9]{6}\.BIN$`).MatchString(path.Base(key)) || strings.Contains(key, "..") || form.DownloadURL != cfg.PublicURL+"/"+strings.ReplaceAll(key, "+", "%2B") {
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
		if _, err = b.prepare(context.Background(), tc.name, tc.size, tc.sha, time.Now()); !errors.Is(err, ota.ErrInvalid) {
			t.Fatal(tc, err)
		}
	}
}

func TestS3FormClaimsKeyBeforeAuthorizing(t *testing.T) {
	var mu sync.Mutex
	keys := make(map[string]bool)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.Header.Get("If-None-Match") != "*" {
			t.Errorf("unexpected reservation: %s %v", r.Method, r.Header.Get("If-None-Match"))
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if keys[r.URL.Path] {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		keys[r.URL.Path] = true
		w.Header().Set("ETag", `"reserved"`)
	}))
	defer server.Close()
	cfg := defaultOTAConfig()
	cfg.Enabled, cfg.PathStyle = true, true
	cfg.Endpoint, cfg.Region, cfg.Bucket = server.URL, "us-east-1", "firmwares"
	cfg.AccessID, cfg.Secret, cfg.PublicURL = "example", "test-only", "https://cdn.example.test"
	b, err := newOTABucket(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 2, 1, 23, 45, 0, time.UTC)
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := b.prepare(context.Background(), "a+b.bin", 3, strings.Repeat("a", 64), now)
			results <- err
		}()
	}
	first, second := <-results, <-results
	mu.Lock()
	defer mu.Unlock()
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), errFirmwareKeyInUse) || !keys["/firmwares/ota/20261202/a+b_012345.bin"] {
		t.Fatalf("unexpected authorizations: %v, %v", first, second)
	}
}

func TestDownloadFirmwareWithSpecialCharacters(t *testing.T) {
	const key = "xiaotai/firmware/20261202/小钛 2.0+build%2B#?_012345.bin"
	const escaped = "/xiaotai/firmware/20261202/%E5%B0%8F%E9%92%9B%202.0%2Bbuild%252B%23%3F_012345.bin"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != escaped || r.URL.Path != "/"+key {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, "firmware")
	}))
	defer server.Close()
	b := otaBucket{cfg: OTAStorageConfig{Prefix: "xiaotai/firmware", PublicURL: server.URL}}
	raw, download, err := b.uploadTarget("小钛 2.0+build%2B#?.bin", time.Date(2026, 12, 2, 1, 23, 45, 0, time.UTC))
	if err != nil || raw != key {
		t.Fatalf("key %q, err %v", raw, err)
	}
	res, err := server.Client().Get(download)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || string(body) != "firmware" {
		t.Fatalf("download %s: %d %q, err %v", download, res.StatusCode, body, err)
	}
}

func TestFirmwareUploadNames(t *testing.T) {
	b := otaBucket{cfg: OTAStorageConfig{Prefix: "xiaotai/firmware", PublicURL: "http://cdn.test"}}
	now := time.Date(2026, 12, 2, 1, 23, 45, 0, time.UTC)
	name := `C:\fakepath\小钛 2.0+build.110.BIN`
	first, download, err := b.uploadTarget(name, now)
	second, _, secondErr := b.uploadTarget(name, now)
	u, parseErr := url.Parse(download)
	if err != nil || secondErr != nil || parseErr != nil || u.Path != "/"+first || first != "xiaotai/firmware/20261202/小钛 2.0+build.110_012345.BIN" || first != second {
		t.Fatal(first, second, download, err, secondErr, parseErr)
	}
	for _, stem := range []string{strings.Repeat("a", 1024), strings.Repeat("钛", 100), strings.Repeat("+", 100)} {
		key, link, err := b.uploadTarget(stem+".bin", now)
		if err != nil || len(path.Base(link)) > 63 || !strings.HasSuffix(key, ".bin") {
			t.Fatal(key, err)
		}
	}
	for _, bad := range []string{".bin", "x\n.bin", "${filename}.bin", "x.zip"} {
		if _, _, err := b.uploadTarget(bad, now); !errors.Is(err, ota.ErrInvalid) {
			t.Errorf("accepted %q", bad)
		}
	}
}

package objstore

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseAndValidateConfig(t *testing.T) {
	cfg, err := ParseConfig([]byte(DefaultJSON()))
	if err != nil {
		t.Fatalf("default config rejected: %v", err)
	}
	if cfg.Enabled || cfg.KeyPrefix != DefaultKeyPrefix || cfg.SignedURLTTLSeconds != 300 || cfg.ASRURLTTLSeconds != 7200 {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
	// Reject unknown fields, null, bad TTLs, HTTP non-loopback, bad prefix, bad bucket.
	for _, raw := range []string{
		`null`,
		`{"enabled":false,"unknown":true}`,
		`{"enabled":false,"signed_url_ttl_seconds":30}`,
		`{"enabled":false,"signed_url_ttl_seconds":901}`,
		`{"enabled":false,"asr_url_ttl_seconds":100}`,
		`{"enabled":false,"key_prefix":"a/../b"}`,
		`{"enabled":true,"endpoint":"http://oss-cn-beijing.aliyuncs.com","region":"cn-beijing","bucket":"my-bucket"}`,
		`{"enabled":true,"endpoint":"https://oss-cn-beijing.aliyuncs.com/path","region":"cn-beijing","bucket":"my-bucket"}`,
		`{"enabled":true,"endpoint":"https://user:pass@oss-cn-beijing.aliyuncs.com","region":"cn-beijing","bucket":"my-bucket"}`,
		`{"enabled":true,"endpoint":"https://oss-cn-beijing.aliyuncs.com","region":"","bucket":"my-bucket"}`,
		`{"enabled":true,"endpoint":"https://oss-cn-beijing.aliyuncs.com","region":"cn-beijing","bucket":"INVALID_BUCKET"}`,
	} {
		if _, err := ParseConfig([]byte(raw)); err == nil {
			t.Errorf("expected rejection for %s", raw)
		}
	}
	// Accept valid HTTPS Aliyun OSS and local loopback MinIO.
	validOSS := `{"enabled":true,"endpoint":"https://oss-cn-beijing.aliyuncs.com","region":"cn-beijing","bucket":"xiaotai-private","key_prefix":"recognition","force_path_style":true,"signed_url_ttl_seconds":300,"asr_url_ttl_seconds":7200}`
	ossCfg, err := ParseConfig([]byte(validOSS))
	if err != nil {
		t.Fatalf("valid OSS rejected: %v", err)
	}
	u, _ := url.Parse(ossCfg.Endpoint)
	if !IsAliyunOSS(u) {
		t.Fatal("expected Aliyun OSS detection")
	}
	// Aliyun OSS must force Virtual-Host even if force_path_style=true.
	if ossCfg.usePathStyle(u) {
		t.Fatal("Aliyun OSS must force virtual-host addressing")
	}
	if ossCfg.ProbeOrigin() != "https://xiaotai-private.oss-cn-beijing.aliyuncs.com" {
		t.Fatalf("unexpected probe origin: %s", ossCfg.ProbeOrigin())
	}
	if len(ossCfg.Scope()) != 64 {
		t.Fatalf("unexpected scope: %q", ossCfg.Scope())
	}
	// Scope changes when bucket or prefix changes.
	ossCfg2 := ossCfg
	ossCfg2.Bucket = "xiaotai-private-2"
	if ossCfg.Scope() == ossCfg2.Scope() {
		t.Fatal("scope must differ across buckets")
	}
}

func TestPublicProbeIPAndSSRFBlock(t *testing.T) {
	for _, blocked := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "168.63.129.16", "::1", "fc00::1", "fe80::1"} {
		if PublicProbeIP(netip.MustParseAddr(blocked)) {
			t.Errorf("expected private/reserved IP %s to be blocked", blocked)
		}
	}
	for _, allowed := range []string{"8.8.8.8", "47.95.1.2", "2400:3200::1"} {
		if !PublicProbeIP(netip.MustParseAddr(allowed)) {
			t.Errorf("expected public IP %s to be allowed", allowed)
		}
	}
	// Probe against local server without trustedOrigin must be rejected by SSRF guard.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer srv.Close()
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Endpoint = srv.URL
	cfg.Region = "us-east-1"
	cfg.Bucket = "rec-test"
	cfg.ForcePathStyle = true
	cfg.AccessKeyID = "ak"
	cfg.AccessKeySecret = "sk"
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Probe(context.Background(), ""); err == nil {
		t.Fatal("expected Probe to block untrusted loopback address")
	}
}

func TestClientPutGetPresignDeleteAndProbe(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	var lastDisposition string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/rec-bucket/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("X-Amz-Content-Sha256") == "STREAMING-AWS4-HMAC-SHA256-PAYLOAD" {
				body = decodeAWSChunked(body)
			}
			objects[key] = body
			w.Header().Set("ETag", `"test-etag"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", itoa(len(data)))
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.Header().Set("ETag", `"test-etag"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if disp := r.URL.Query().Get("response-content-disposition"); disp != "" {
				lastDisposition = disp
				w.Header().Set("Content-Disposition", disp)
			}
			w.Header().Set("Content-Length", itoa(len(data)))
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.Header().Set("ETag", `"test-etag"`)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Endpoint = srv.URL
	cfg.Region = "cn-beijing"
	cfg.Bucket = "rec-bucket"
	cfg.KeyPrefix = "recognition"
	cfg.ForcePathStyle = true
	cfg.AccessKeyID = "test-ak"
	cfg.AccessKeySecret = "test-sk"

	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Probe with trustedOrigin succeeds (Put -> PresignGet -> GET 200 -> Delete).
	if err := client.Probe(ctx, cfg.ProbeOrigin()); err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	mu.Lock()
	if _, stillExists := objects["recognition/.storage-check"]; stillExists {
		mu.Unlock()
		t.Fatal("probe object was not deleted")
	}
	mu.Unlock()

	// Put / Get / PresignGet (with disposition) / Delete.
	key := client.Key("audio_asr_llm", "20261214", "dev1", "pub1", "source", "01.ogg")
	payload := []byte("hello-ogg-audio")
	if err := client.Put(ctx, key, bytes.NewReader(payload), int64(len(payload)), "audio/ogg"); err != nil {
		t.Fatalf("Put failed: %v", err)
	}
	got, err := client.GetBytes(ctx, key, 1024)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("GetBytes = %q, err=%v", got, err)
	}
	signed, exp, err := client.PresignGet(ctx, key, 2*time.Minute, "AI会议纪要-2026.ogg")
	if err != nil || !exp.After(time.Now()) {
		t.Fatalf("PresignGet failed: %v", err)
	}
	resp, err := http.Get(signed)
	if err != nil {
		t.Fatalf("GET signed failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(body, payload) {
		t.Fatalf("signed GET status=%d body=%q", resp.StatusCode, body)
	}
	if !strings.Contains(lastDisposition, "attachment;") || !strings.Contains(lastDisposition, "filename*=UTF-8''") {
		t.Fatalf("unexpected disposition: %q", lastDisposition)
	}
	if err := client.Delete(ctx, key); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	// Deleting non-existent key is idempotent.
	if err := client.Delete(ctx, key); err != nil {
		t.Fatalf("idempotent Delete failed: %v", err)
	}
}

func decodeAWSChunked(raw []byte) []byte {
	var out bytes.Buffer
	for len(raw) > 0 {
		idx := bytes.Index(raw, []byte("\r\n"))
		if idx < 0 {
			break
		}
		header := string(raw[:idx])
		if semi := strings.IndexByte(header, ';'); semi >= 0 {
			header = header[:semi]
		}
		var n int
		for _, ch := range header {
			n *= 16
			switch {
			case ch >= '0' && ch <= '9':
				n += int(ch - '0')
			case ch >= 'a' && ch <= 'f':
				n += int(ch-'a') + 10
			case ch >= 'A' && ch <= 'F':
				n += int(ch-'A') + 10
			}
		}
		raw = raw[idx+2:]
		if n == 0 || len(raw) < n {
			break
		}
		out.Write(raw[:n])
		raw = raw[n:]
		if bytes.HasPrefix(raw, []byte("\r\n")) {
			raw = raw[2:]
		}
	}
	return out.Bytes()
}

func TestAliyunRegionNormalization(t *testing.T) {
	ossURL, _ := url.Parse("https://oss-cn-shenzhen.aliyuncs.com")
	minioURL, _ := url.Parse("https://minio.example.com")

	if got := S3Region(ossURL, "cn-shenzhen"); got != "oss-cn-shenzhen" {
		t.Fatalf("S3Region(oss, cn-shenzhen) = %q, want oss-cn-shenzhen", got)
	}
	if got := S3Region(ossURL, "oss-cn-shenzhen"); got != "oss-cn-shenzhen" {
		t.Fatalf("S3Region(oss, oss-cn-shenzhen) = %q, want oss-cn-shenzhen", got)
	}
	if got := S3Region(minioURL, "cn-shenzhen"); got != "cn-shenzhen" {
		t.Fatalf("S3Region(minio, cn-shenzhen) = %q, want cn-shenzhen", got)
	}
	if got := AliyunNativeRegion("oss-cn-shenzhen"); got != "cn-shenzhen" {
		t.Fatalf("AliyunNativeRegion(oss-cn-shenzhen) = %q, want cn-shenzhen", got)
	}
	if got := AliyunNativeRegion("cn-shenzhen"); got != "cn-shenzhen" {
		t.Fatalf("AliyunNativeRegion(cn-shenzhen) = %q, want cn-shenzhen", got)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

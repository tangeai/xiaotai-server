package admin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"

	"thing-connect/internal/ota"
)

type firmwareForm struct {
	Action      string            `json:"action"`
	Fields      map[string]string `json:"fields"`
	DownloadURL string            `json:"download_url"`
}

func (b *otaBucket) prepare(ctx context.Context, name string, size int64, sha string, now time.Time) (firmwareForm, error) {
	if !b.cfg.Enabled {
		return firmwareForm{}, ErrOTAStorageDisabled
	}
	digest, err := hex.DecodeString(sha)
	if err != nil || len(digest) != sha256.Size || size < 1 || size > b.cfg.Max {
		return firmwareForm{}, ota.ErrInvalid
	}
	key, download, err := b.uploadTarget(name, now)
	if err != nil {
		return firmwareForm{}, err
	}
	form, err := b.postPolicy(ctx, key, size, digest, false)
	if err != nil {
		return firmwareForm{}, err
	}
	// S3 POST policies cannot express If-None-Match. Claim this exact key
	// atomically before handing the client a form that can write to it.
	endpoint, _ := url.Parse(b.cfg.Endpoint)
	if !isAliyunOSS(endpoint) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		opts := minio.PutObjectOptions{ContentType: "application/octet-stream", DisableMultipart: true}
		opts.SetMatchETagExcept("*")
		if _, err := b.client.PutObject(ctx, b.cfg.Bucket, key, bytes.NewReader(nil), 0, opts); err != nil {
			return firmwareForm{}, firmwareWriteError(err)
		}
	}
	form.DownloadURL = download
	return form, nil
}

func isAliyunOSS(endpoint *url.URL) bool {
	return strings.HasPrefix(endpoint.Hostname(), "oss-") && strings.HasSuffix(endpoint.Hostname(), ".aliyuncs.com")
}

func (b *otaBucket) postPolicy(ctx context.Context, key string, size int64, digest []byte, probe bool) (firmwareForm, error) {
	endpoint, _ := url.Parse(b.cfg.Endpoint)
	now := time.Now().UTC()
	expiry := now.Add(10 * time.Minute)
	if isAliyunOSS(endpoint) {
		return b.ossPostPolicy(endpoint, key, size, now, expiry, probe)
	}
	policy := minio.NewPostPolicy()
	for _, err := range []error{
		policy.SetBucket(b.cfg.Bucket),
		policy.SetKey(key),
		policy.SetExpires(expiry),
		policy.SetContentLengthRange(size, size),
		policy.SetUserData("checksum-sha256", base64.StdEncoding.EncodeToString(digest)),
	} {
		if err != nil {
			return firmwareForm{}, err
		}
	}
	action, fields, err := b.client.PresignedPostPolicy(ctx, policy)
	if err != nil {
		return firmwareForm{}, err
	}
	return firmwareForm{Action: action.String(), Fields: fields}, nil
}

// OSS PostObject V4 signs the base64 policy with a date- and region-scoped key.
func (b *otaBucket) ossPostPolicy(endpoint *url.URL, key string, size int64, now, expiry time.Time, probe bool) (firmwareForm, error) {
	endpoint.Host = b.cfg.Bucket + "." + endpoint.Host
	date := now.Format("20060102")
	fields := map[string]string{
		"key":                     key,
		"x-oss-credential":        strings.Join([]string{b.cfg.AccessID, date, b.cfg.Region, "oss", "aliyun_v4_request"}, "/"),
		"x-oss-date":              now.Format("20060102T150405Z"),
		"x-oss-signature-version": "OSS4-HMAC-SHA256",
	}
	if !probe {
		fields["x-oss-forbid-overwrite"] = "true"
	}
	conditions := []any{map[string]string{"bucket": b.cfg.Bucket}, []any{"content-length-range", size, size}}
	for k, v := range fields {
		conditions = append(conditions, map[string]string{k: v})
	}
	policy, err := json.Marshal(map[string]any{"expiration": expiry.Format(time.RFC3339), "conditions": conditions})
	if err != nil {
		return firmwareForm{}, err
	}
	fields["policy"] = base64.StdEncoding.EncodeToString(policy)
	signingKey := []byte("aliyun_v4" + b.cfg.Secret)
	for _, part := range []string{date, b.cfg.Region, "oss", "aliyun_v4_request", fields["policy"]} {
		mac := hmac.New(sha256.New, signingKey)
		mac.Write([]byte(part))
		signingKey = mac.Sum(nil)
	}
	fields["x-oss-signature"] = hex.EncodeToString(signingKey)
	return firmwareForm{Action: endpoint.String(), Fields: fields}, nil
}

// UploadOrigin restricts browser connections to the configured object store.
func (f *OTAFiles) UploadOrigin() string {
	b := f.current.Load()
	if !b.cfg.Enabled {
		return ""
	}
	return b.cfg.uploadOrigin()
}

func (c OTAStorageConfig) uploadOrigin() string {
	endpoint, err := url.Parse(c.Endpoint)
	if err != nil || endpoint.Host == "" {
		return ""
	}
	if !c.PathStyle || isAliyunOSS(endpoint) {
		endpoint.Host = c.Bucket + "." + endpoint.Host
	}
	return endpoint.Scheme + "://" + endpoint.Host
}

// SetOTAProbeStorage allows the storage origin provisioned in the server YAML.
func (t *ConfigTester) SetOTAProbeStorage(cfg OTAStorageConfig) {
	t.trustedOTAOrigin = cfg.uploadOrigin()
}

func publicProbeIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	if ip.Is6() {
		return netip.MustParsePrefix("2000::/3").Contains(ip) && !netip.MustParsePrefix("2002::/16").Contains(ip) && !netip.MustParsePrefix("2001::/32").Contains(ip)
	}
	return !netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && !netip.MustParsePrefix("0.0.0.0/8").Contains(ip) && !netip.MustParsePrefix("240.0.0.0/4").Contains(ip) && ip.String() != "168.63.129.16"
}

func (b *otaBucket) probeWrite(ctx context.Context, trustedOrigin string) bool {
	const marker = "OTA storage check\n"
	digest := sha256.Sum256([]byte(marker))
	key := path.Join(strings.Trim(b.cfg.Prefix, "/"), ".upload-check")
	form, err := b.postPolicy(ctx, key, int64(len(marker)), digest[:], true)
	if err != nil {
		return false
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for k, v := range form.Fields {
		if writer.WriteField(k, v) != nil {
			return false
		}
	}
	part, err := writer.CreateFormFile("file", ".upload-check")
	if err != nil {
		return false
	}
	if _, err = part.Write([]byte(marker)); err != nil || writer.Close() != nil {
		return false
	}
	target, err := url.Parse(form.Action)
	if err != nil {
		return false
	}
	address, err := probeAddress(ctx, target, trustedOrigin)
	if err != nil {
		return false
	}
	// This transport connects only to the resolved destination. Use the storage
	// authority for the virtual-host request and TLS identity.
	dialer := net.Dialer{}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, address)
		},
		TLSClientConfig: &tls.Config{ServerName: target.Hostname(), MinVersion: tls.VersionTLS12},
	}
	defer transport.CloseIdleConnections()
	requestURL := url.URL{Scheme: "https", Host: "storage.invalid", Path: target.Path}
	if target.Scheme == "http" {
		requestURL.Scheme = "http"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL.String(), &body)
	if err != nil {
		return false
	}
	req.Host = target.Host
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300
}

func probeAddress(ctx context.Context, target *url.URL, trustedOrigin string) (string, error) {
	host := target.Hostname()
	port := target.Port()
	if port == "" {
		if target.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	if target.Scheme+"://"+target.Host == trustedOrigin {
		return net.JoinHostPort(host, port), nil
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return "", err
	}
	if len(addresses) == 0 {
		return "", errors.New("存储地址无法解析")
	}
	for _, ip := range addresses {
		if !publicProbeIP(ip) {
			return "", errors.New("内网存储地址须由服务端配置")
		}
	}
	return net.JoinHostPort(addresses[0].String(), port), nil
}

// Package objstore wraps private S3-compatible object storage (including Aliyun OSS
// and self-hosted MinIO) over a single minio-go/v7 client with SSRF-safe probing.
package objstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/s3utils"
)

var (
	ErrDisabled = errors.New("请先配置 AI 识别私有对象存储")
	ErrInvalid  = errors.New("请检查对象存储配置参数")
	ErrNotFound = errors.New("存储对象不存在")
)

const (
	DefaultKeyPrefix           = "recognition"
	DefaultSignedURLTTLSeconds = 300
	DefaultASRURLTTLSeconds    = 7200
	MinSignedURLTTLSeconds     = 60
	MaxSignedURLTTLSeconds     = 900
	MinASRURLTTLSeconds        = 600
	MaxASRURLTTLSeconds        = 14400
)

var regionPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Config holds public settings and credentials for private object storage.
// Credentials are omitted from JSON serialization because Admin stores them
// separately in the encrypted secret payload.
type Config struct {
	Enabled             bool   `json:"enabled" yaml:"enabled"`
	Endpoint            string `json:"endpoint" yaml:"endpoint"`
	Region              string `json:"region" yaml:"region"`
	Bucket              string `json:"bucket" yaml:"bucket"`
	KeyPrefix           string `json:"key_prefix" yaml:"key_prefix"`
	ForcePathStyle      bool   `json:"force_path_style" yaml:"force_path_style"`
	SignedURLTTLSeconds int    `json:"signed_url_ttl_seconds" yaml:"signed_url_ttl_seconds"`
	ASRURLTTLSeconds    int    `json:"asr_url_ttl_seconds" yaml:"asr_url_ttl_seconds"`
	AccessKeyID         string `json:"-" yaml:"access_key_id"`
	AccessKeySecret     string `json:"-" yaml:"access_key_secret"`
}

func DefaultConfig() Config {
	return Config{
		KeyPrefix:           DefaultKeyPrefix,
		SignedURLTTLSeconds: DefaultSignedURLTTLSeconds,
		ASRURLTTLSeconds:    DefaultASRURLTTLSeconds,
	}
}

func DefaultJSON() string {
	raw, _ := json.Marshal(DefaultConfig())
	return string(raw)
}

// ParseConfig strictly decodes the public configuration JSON.
func ParseConfig(raw []byte) (Config, error) {
	c := DefaultConfig()
	if strings.TrimSpace(string(raw)) == "null" {
		return c, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&c) != nil {
		return c, ErrInvalid
	}
	if dec.Decode(new(any)) != io.EOF {
		return c, ErrInvalid
	}
	return c, c.Validate()
}

// DecodeSecrets strictly decodes the private credentials JSON.
func DecodeSecrets(raw []byte) (accessKeyID, accessKeySecret string, err error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", "", nil
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return "", "", errors.New("对象存储密钥格式无效")
	}
	var s struct {
		AccessKeyID     string `json:"access_key_id"`
		AccessKeySecret string `json:"access_key_secret"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&s) != nil || dec.Decode(new(any)) != io.EOF {
		return "", "", errors.New("对象存储密钥格式无效")
	}
	return s.AccessKeyID, s.AccessKeySecret, nil
}

// ResolveConfig decodes public settings and merges credentials from secrets.
func ResolveConfig(value, secrets []byte) (Config, error) {
	c, err := ParseConfig(value)
	if err != nil {
		return c, err
	}
	id, secret, err := DecodeSecrets(secrets)
	if err != nil {
		return c, err
	}
	c.AccessKeyID = id
	c.AccessKeySecret = secret
	return c, nil
}

func (c Config) Validate() error {
	if c.SignedURLTTLSeconds < MinSignedURLTTLSeconds || c.SignedURLTTLSeconds > MaxSignedURLTTLSeconds {
		return errors.New("用户签名链接有效期须在 60 至 900 秒之间")
	}
	if c.ASRURLTTLSeconds < MinASRURLTTLSeconds || c.ASRURLTTLSeconds > MaxASRURLTTLSeconds {
		return errors.New("转写签名链接有效期须在 600 至 14400 秒之间")
	}
	if len(c.KeyPrefix) > 128 || strings.IndexFunc(c.KeyPrefix, unicode.IsControl) >= 0 {
		return errors.New("对象前缀无效")
	}
	for _, part := range strings.Split(c.KeyPrefix, "/") {
		if part == "." || part == ".." {
			return errors.New("对象前缀无效")
		}
	}
	if !c.Enabled {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(c.Endpoint))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || strings.ContainsAny(u.Host, ";*'") ||
		strings.IndexFunc(u.Host, unicode.IsControl) >= 0 {
		return errors.New("请检查对象存储 Endpoint 地址")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isLoopbackHost(u.Hostname())) {
		return errors.New("对象存储 Endpoint 必须使用 HTTPS 地址")
	}
	if !regionPattern.MatchString(strings.TrimSpace(c.Region)) {
		return errors.New("请检查对象存储区域配置")
	}
	if s3utils.CheckValidBucketNameStrict(c.Bucket) != nil {
		return errors.New("请检查对象存储 Bucket 名称")
	}
	return nil
}

func (c Config) ValidateCredentials() error {
	if !c.Enabled {
		return nil
	}
	id := strings.TrimSpace(c.AccessKeyID)
	secret := strings.TrimSpace(c.AccessKeySecret)
	if id == "" || secret == "" || strings.IndexFunc(id, unicode.IsControl) >= 0 || strings.IndexFunc(secret, unicode.IsControl) >= 0 {
		return errors.New("启用私有对象存储须填写完整的 AccessKey ID 和 AccessKey Secret")
	}
	return nil
}

// Scope returns SHA256(bucket + "|" + endpoint + "|" + key_prefix) to guard
// retention workers against deleting keys after switching buckets.
func (c Config) Scope() string {
	if !c.Enabled {
		return ""
	}
	endpoint := strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	prefix := strings.Trim(strings.TrimSpace(c.KeyPrefix), "/")
	raw := c.Bucket + "|" + endpoint + "|" + prefix
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// ProbeOrigin returns the scheme://host origin used when connecting to the
// bucket, accounting for virtual-host addressing on Aliyun OSS or S3.
func (c Config) ProbeOrigin() string {
	u, err := url.Parse(strings.TrimSpace(c.Endpoint))
	if err != nil || u.Host == "" {
		return ""
	}
	if !c.usePathStyle(u) {
		u.Host = c.Bucket + "." + u.Host
	}
	return u.Scheme + "://" + u.Host
}

func (c Config) usePathStyle(endpoint *url.URL) bool {
	if IsAliyunOSS(endpoint) {
		return false
	}
	return c.ForcePathStyle
}

func (c Config) SignedURLTTL() time.Duration {
	if c.SignedURLTTLSeconds <= 0 {
		return DefaultSignedURLTTLSeconds * time.Second
	}
	return time.Duration(c.SignedURLTTLSeconds) * time.Second
}

func (c Config) ASRURLTTL() time.Duration {
	if c.ASRURLTTLSeconds <= 0 {
		return DefaultASRURLTTLSeconds * time.Second
	}
	return time.Duration(c.ASRURLTTLSeconds) * time.Second
}

// IsAliyunOSS identifies Aliyun OSS endpoints which require Virtual-Host addressing.
func IsAliyunOSS(endpoint *url.URL) bool {
	if endpoint == nil {
		return false
	}
	host := strings.ToLower(endpoint.Hostname())
	return strings.HasPrefix(host, "oss-") && strings.HasSuffix(host, ".aliyuncs.com")
}

// S3Region returns the region string expected by S3-compatible V4 signing.
// Aliyun OSS S3 compatibility expects the "oss-" prefix (e.g. "oss-cn-shenzhen"),
// while users commonly enter the bare region ID ("cn-shenzhen").
func S3Region(endpoint *url.URL, region string) string {
	r := strings.TrimSpace(region)
	if IsAliyunOSS(endpoint) && r != "" && !strings.HasPrefix(r, "oss-") {
		return "oss-" + r
	}
	return r
}

// AliyunNativeRegion returns the bare region ID expected by Aliyun OSS native
// V4 PostObject signing (e.g. "cn-shenzhen"), stripping any leading "oss-".
func AliyunNativeRegion(region string) string {
	r := strings.TrimSpace(region)
	return strings.TrimPrefix(r, "oss-")
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(h)
	return err == nil && addr.IsLoopback()
}

// PublicProbeIP reports whether ip is a publicly routable unicast address,
// blocking private, loopback, link-local, CGNAT, and metadata IP ranges.
func PublicProbeIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	if ip.Is6() {
		return netip.MustParsePrefix("2000::/3").Contains(ip) &&
			!netip.MustParsePrefix("2002::/16").Contains(ip) &&
			!netip.MustParsePrefix("2001::/32").Contains(ip)
	}
	return !netip.MustParsePrefix("100.64.0.0/10").Contains(ip) &&
		!netip.MustParsePrefix("0.0.0.0/8").Contains(ip) &&
		!netip.MustParsePrefix("240.0.0.0/4").Contains(ip) &&
		ip.String() != "168.63.129.16"
}

// ProbeAddress resolves target while preventing SSRF into private networks
// unless target matches the explicitly server-configured trustedOrigin.
func ProbeAddress(ctx context.Context, target *url.URL, trustedOrigin string) (string, error) {
	if target == nil || target.Hostname() == "" {
		return "", errors.New("存储地址无效")
	}
	host := target.Hostname()
	port := target.Port()
	if port == "" {
		if target.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	if trustedOrigin != "" && target.Scheme+"://"+target.Host == trustedOrigin {
		return net.JoinHostPort(host, port), nil
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		slog.WarnContext(ctx, "objstore probe dns lookup failed", "host", host, "err", err)
		return "", errors.New("存储地址无法解析")
	}
	if len(addresses) == 0 {
		return "", errors.New("存储地址无法解析")
	}
	for _, ip := range addresses {
		if !PublicProbeIP(ip) {
			return "", errors.New("内网存储地址须由服务端配置")
		}
	}
	return net.JoinHostPort(addresses[0].String(), port), nil
}

// Client manages operations against a configured private object store.
type Client struct {
	cfg    Config
	scope  string
	client *minio.Client
}

// New constructs a Client. When cfg.Enabled is false, returns a disabled Client
// whose Enabled() is false and whose data operations return ErrDisabled.
func New(cfg Config) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return &Client{cfg: cfg}, nil
	}
	if err := cfg.ValidateCredentials(); err != nil {
		return nil, err
	}
	mc, err := newMinioClient(cfg, nil)
	if err != nil {
		return nil, err
	}
	return &Client{cfg: cfg, scope: cfg.Scope(), client: mc}, nil
}

func newMinioClient(cfg Config, transport http.RoundTripper) (*minio.Client, error) {
	u, err := url.Parse(strings.TrimSpace(cfg.Endpoint))
	if err != nil {
		return nil, err
	}
	lookup := minio.BucketLookupDNS
	if cfg.usePathStyle(u) {
		lookup = minio.BucketLookupPath
	}
	opts := &minio.Options{
		Creds:        credentials.NewStaticV4(strings.TrimSpace(cfg.AccessKeyID), strings.TrimSpace(cfg.AccessKeySecret), ""),
		Secure:       u.Scheme == "https",
		Region:       S3Region(u, cfg.Region),
		BucketLookup: lookup,
		Transport:    transport,
	}
	return minio.New(u.Host, opts)
}

func (c *Client) Enabled() bool { return c != nil && c.client != nil && c.cfg.Enabled }
func (c *Client) Config() Config {
	if c == nil {
		return DefaultConfig()
	}
	return c.cfg
}
func (c *Client) Scope() string {
	if c == nil {
		return ""
	}
	return c.scope
}

// Key builds an object key rooted under the configured KeyPrefix.
func (c *Client) Key(parts ...string) string {
	clean := make([]string, 0, len(parts)+1)
	if prefix := strings.Trim(strings.TrimSpace(c.cfg.KeyPrefix), "/"); prefix != "" {
		clean = append(clean, prefix)
	}
	for _, p := range parts {
		if trimmed := strings.Trim(strings.TrimSpace(p), "/"); trimmed != "" {
			clean = append(clean, trimmed)
		}
	}
	return path.Join(clean...)
}

func (c *Client) Put(ctx context.Context, key string, body io.Reader, size int64, contentType string) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = "application/octet-stream"
	}
	opts := minio.PutObjectOptions{
		ContentType:      contentType,
		DisableMultipart: size >= 0 && size <= 32<<20,
	}
	_, err := c.client.PutObject(ctx, c.cfg.Bucket, key, body, size, opts)
	return err
}

func (c *Client) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if !c.Enabled() {
		return nil, ErrDisabled
	}
	obj, err := c.client.GetObject(ctx, c.cfg.Bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, classifyReadError(err)
	}
	if _, err := obj.Stat(); err != nil {
		_ = obj.Close()
		return nil, classifyReadError(err)
	}
	return obj, nil
}

func (c *Client) GetBytes(ctx context.Context, key string, maxBytes int64) ([]byte, error) {
	rc, err := c.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	if maxBytes <= 0 {
		return io.ReadAll(rc)
	}
	data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, classifyReadError(err)
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("存储对象超过读取上限")
	}
	return data, nil
}

func (c *Client) Delete(ctx context.Context, key string) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	if strings.TrimSpace(key) == "" {
		return nil
	}
	err := c.client.RemoveObject(ctx, c.cfg.Bucket, key, minio.RemoveObjectOptions{})
	if err != nil && isNotFoundError(err) {
		return nil
	}
	return err
}

// PresignGet issues a time-limited GET URL. When attachmentFilename is non-empty,
// response-content-disposition is signed to trigger browser download with that name.
func (c *Client) PresignGet(ctx context.Context, key string, ttl time.Duration, attachmentFilename string) (string, time.Time, error) {
	if !c.Enabled() {
		return "", time.Time{}, ErrDisabled
	}
	if ttl <= 0 {
		ttl = c.cfg.SignedURLTTL()
	}
	reqParams := make(url.Values)
	if attachmentFilename != "" {
		reqParams.Set("response-content-disposition", AttachmentDisposition(attachmentFilename))
	}
	expiresAt := time.Now().UTC().Add(ttl)
	u, err := c.client.PresignedGetObject(ctx, c.cfg.Bucket, key, ttl, reqParams)
	if err != nil {
		return "", time.Time{}, err
	}
	return u.String(), expiresAt, nil
}

// AttachmentDisposition builds an RFC 6266 / RFC 5987 Content-Disposition header
// value safe against header injection while preserving UTF-8 filenames.
func AttachmentDisposition(filename string) string {
	cleaned := sanitizeFilename(filename)
	ascii := asciiFallbackFilename(cleaned)
	encoded := percentEncodeRFC5987(cleaned)
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, encoded)
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, `\`, "_")
	name = strings.ReplaceAll(name, "/", "_")
	var b strings.Builder
	for _, r := range name {
		if unicode.IsControl(r) || r == '"' || r == ';' {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" || out == "." || out == ".." {
		return "download"
	}
	return out
}

func asciiFallbackFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' && r != ';' {
			b.WriteRune(r)
		} else if r == '.' {
			b.WriteByte('.')
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" || strings.HasPrefix(out, ".") {
		return "download" + path.Ext(name)
	}
	return out
}

func percentEncodeRFC5987(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// Probe verifies end-to-end Put -> PresignGet -> HTTP GET 200 -> Delete permissions
// while enforcing SSRF boundaries against private addresses unless trustedOrigin matches.
func (c *Client) Probe(ctx context.Context, trustedOrigin string) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	endpointURL, err := url.Parse(strings.TrimSpace(c.cfg.Endpoint))
	if err != nil {
		return errors.New("存储地址无效")
	}
	target := *endpointURL
	if !c.cfg.usePathStyle(endpointURL) {
		target.Host = c.cfg.Bucket + "." + endpointURL.Host
	}
	address, err := ProbeAddress(ctx, &target, trustedOrigin)
	if err != nil {
		return err
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(dctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(dctx, network, address)
		},
		TLSClientConfig: &tls.Config{ServerName: target.Hostname(), MinVersion: tls.VersionTLS12},
	}
	defer transport.CloseIdleConnections()

	probeClient, err := newMinioClient(c.cfg, transport)
	if err != nil {
		return errors.New("无法初始化对象存储探测客户端")
	}
	key := c.Key(".storage-check")
	const marker = "ThingConnect recognition storage check\n"
	opts := minio.PutObjectOptions{ContentType: "text/plain", DisableMultipart: true}
	if _, err := probeClient.PutObject(ctx, c.cfg.Bucket, key, strings.NewReader(marker), int64(len(marker)), opts); err != nil {
		resp := minio.ToErrorResponse(err)
		slog.WarnContext(ctx, "objstore probe PutObject failed", "bucket", c.cfg.Bucket, "region", S3Region(endpointURL, c.cfg.Region), "code", resp.Code, "status", resp.StatusCode, "err", err)
		return errors.New("对象存储写入探测失败，请检查区域、Bucket、凭证和 PutObject 权限")
	}
	signedURL, err := probeClient.PresignedGetObject(ctx, c.cfg.Bucket, key, 60*time.Second, nil)
	if err != nil {
		_ = probeClient.RemoveObject(ctx, c.cfg.Bucket, key, minio.RemoveObjectOptions{})
		return errors.New("对象存储签名生成失败")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL.String(), nil)
	if err != nil {
		_ = probeClient.RemoveObject(ctx, c.cfg.Bucket, key, minio.RemoveObjectOptions{})
		return errors.New("对象存储读取请求构造失败")
	}
	httpClient := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		_ = probeClient.RemoveObject(ctx, c.cfg.Bucket, key, minio.RemoveObjectOptions{})
		return errors.New("对象存储签名链接读取失败，请检查 GetObject 权限和网络连通性")
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1024))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || readErr != nil || string(body) != marker {
		_ = probeClient.RemoveObject(ctx, c.cfg.Bucket, key, minio.RemoveObjectOptions{})
		return errors.New("对象存储签名链接校验失败，请检查 GetObject 权限")
	}
	if err := probeClient.RemoveObject(ctx, c.cfg.Bucket, key, minio.RemoveObjectOptions{}); err != nil {
		resp := minio.ToErrorResponse(err)
		slog.WarnContext(ctx, "objstore probe RemoveObject failed", "bucket", c.cfg.Bucket, "region", S3Region(endpointURL, c.cfg.Region), "code", resp.Code, "status", resp.StatusCode, "err", err)
		return errors.New("对象存储删除探测失败，请检查 DeleteObject 权限")
	}
	return nil
}

func isNotFoundError(err error) bool {
	resp := minio.ToErrorResponse(err)
	return resp.StatusCode == http.StatusNotFound || resp.Code == "NoSuchKey" || resp.Code == "NoSuchObject"
}

func classifyReadError(err error) error {
	if isNotFoundError(err) {
		return ErrNotFound
	}
	return err
}

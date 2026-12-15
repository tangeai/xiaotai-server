package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/s3utils"

	"thing-connect/internal/objstore"
	"thing-connect/internal/ota"
)

const otaDefaults = `{"enabled":false,"endpoint":"","region":"auto","bucket":"","access_key_id":"","key_prefix":"ota","public_base_url":"","force_path_style":false,"max_file_bytes":16777216}`

var ErrOTAStorageDisabled = errors.New("未配置固件对象存储，请先配置 OSS 或直接填写外部 HTTP 或 HTTPS 下载地址")

var errFirmwareKeyInUse = errors.New("同一秒内已有同名固件，请重新上传")

func firmwareWriteError(err error) error {
	resp := minio.ToErrorResponse(err)
	if resp.StatusCode == 412 || resp.Code == "ConditionalRequestConflict" || resp.Code == "FileAlreadyExists" {
		return errFirmwareKeyInUse
	}
	return err
}

type OTAStorageConfig struct {
	Enabled   bool   `json:"enabled" yaml:"enabled"`
	Endpoint  string `json:"endpoint" yaml:"endpoint"`
	Region    string `json:"region" yaml:"region"`
	Bucket    string `json:"bucket" yaml:"bucket"`
	AccessID  string `json:"access_key_id" yaml:"access_key_id"`
	Secret    string `json:"-" yaml:"access_key_secret"`
	Prefix    string `json:"key_prefix" yaml:"key_prefix"`
	PublicURL string `json:"public_base_url" yaml:"public_base_url"`
	PathStyle bool   `json:"force_path_style" yaml:"force_path_style"`
	Max       int64  `json:"max_file_bytes" yaml:"max_file_bytes"`
}

func defaultOTAConfig() OTAStorageConfig {
	return OTAStorageConfig{Region: "auto", Prefix: "ota", Max: 16 << 20}
}

func parseOTAConfig(raw json.RawMessage) (OTAStorageConfig, error) {
	c := defaultOTAConfig()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if strings.TrimSpace(string(raw)) == "null" || dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF {
		return c, errors.New("请检查固件存储配置字段")
	}
	return c, c.validate()
}

func (c OTAStorageConfig) validate() error {
	if c.Max < 1<<20 || c.Max > 64<<20 {
		return errors.New("固件大小上限须为 1 至 64 MiB")
	}
	if !c.Enabled {
		return nil
	}
	u, e := url.Parse(c.Endpoint)
	public, pe := url.Parse(c.PublicURL)
	if e != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(u.Host, ";*'") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || !ota.ValidDownloadURL(c.PublicURL) || pe != nil || public.RawQuery != "" || public.Fragment != "" || s3utils.CheckValidBucketNameStrict(c.Bucket) != nil || strings.TrimSpace(c.AccessID) == "" || c.Region == "" {
		return errors.New("请检查 OSS Endpoint、区域、Bucket、访问密钥 ID 和 HTTP 或 HTTPS 下载前缀")
	}
	for _, part := range strings.Split(c.Prefix, "/") {
		if part == "." || part == ".." {
			return errors.New("对象前缀无效")
		}
	}
	return nil
}

type UploadedFirmware struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type OTAFileStore interface {
	Save(context.Context, string, io.Reader) (UploadedFirmware, error)
}

type otaBucket struct {
	client   *minio.Client
	cfg      OTAStorageConfig
	revision int64
}

func newOTABucket(c OTAStorageConfig) (*otaBucket, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	b := &otaBucket{cfg: c}
	if !c.Enabled {
		return b, nil
	}
	if strings.TrimSpace(c.Secret) == "" {
		return nil, errors.New("启用固件上传须配置访问密钥")
	}
	u, _ := url.Parse(c.Endpoint)
	lookup := minio.BucketLookupDNS
	if c.PathStyle {
		lookup = minio.BucketLookupPath
	}
	var err error
	b.client, err = minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(c.AccessID, c.Secret, ""), Secure: u.Scheme == "https", Region: objstore.S3Region(u, c.Region), BucketLookup: lookup})
	return b, err
}

// Escape one object-key segment. Spaces in URL paths must be %20.
func escapeOTAPathSegment(segment string) string {
	return strings.ReplaceAll(url.QueryEscape(segment), "+", "%20")
}

// Bound the escaped filename as well as the complete URL consumed by the device.
func (b *otaBucket) uploadTarget(name string, now time.Time) (key, download string, err error) {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	switch strings.ToLower(ext) {
	case ".bin", ".rbl", ".ota", ".img":
	default:
		return "", "", ota.ErrInvalid
	}
	if strings.TrimSpace(stem) == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 || !utf8.ValidString(name) || strings.Contains(name, "${") {
		return "", "", ota.ErrInvalid
	}
	now = now.UTC()
	suffix := "_" + now.Format("150405") + ext
	// Leave room for a terminator in a 64-byte filename buffer.
	remaining := 63 - len(suffix)
	end := 0
	for i, r := range stem {
		remaining -= len(escapeOTAPathSegment(string(r)))
		if remaining < 0 {
			break
		}
		end = i + utf8.RuneLen(r)
	}
	key = path.Join(strings.Trim(b.cfg.Prefix, "/"), now.Format("20060102"), stem[:end]+suffix)
	segments := strings.Split(key, "/")
	for i, segment := range segments {
		segments[i] = escapeOTAPathSegment(segment)
	}
	download, err = url.JoinPath(b.cfg.PublicURL, strings.Join(segments, "/"))
	if err != nil || len(download) > ota.MaxDownloadURLBytes || !ota.ValidDownloadURL(download) {
		return "", "", ota.ErrInvalid
	}
	return key, download, nil
}

func (b *otaBucket) Save(ctx context.Context, name string, reader io.Reader) (UploadedFirmware, error) {
	if b.client == nil {
		return UploadedFirmware{}, ErrOTAStorageDisabled
	}
	key, download, err := b.uploadTarget(name, time.Now())
	if err != nil {
		return UploadedFirmware{}, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, b.cfg.Max+1))
	if err != nil {
		return UploadedFirmware{}, err
	}
	if len(data) == 0 || int64(len(data)) > b.cfg.Max {
		return UploadedFirmware{}, ota.ErrInvalid
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	opts := minio.PutObjectOptions{ContentType: "application/octet-stream", DisableMultipart: true}
	opts.SetMatchETagExcept("*")
	_, err = b.client.PutObject(ctx, b.cfg.Bucket, key, bytes.NewReader(data), int64(len(data)), opts)
	if err != nil {
		return UploadedFirmware{}, firmwareWriteError(err)
	}
	return UploadedFirmware{download, int64(len(data)), digest}, nil
}

type OTAFiles struct {
	current  atomic.Pointer[otaBucket]
	fallback *otaBucket
}

func NewOTAFiles(cfg OTAStorageConfig) (*OTAFiles, error) {
	b, err := newOTABucket(cfg)
	if err != nil {
		return nil, err
	}
	f := &OTAFiles{fallback: b}
	// YAML is eligible only after the registry confirms no published entry exists.
	f.current.Store(&otaBucket{cfg: defaultOTAConfig(), revision: -1})
	return f, nil
}

func resolveOTAConfig(value, secrets json.RawMessage) (OTAStorageConfig, error) {
	c, err := parseOTAConfig(value)
	if err != nil {
		return c, err
	}
	var secret struct {
		Value string `json:"access_key_secret"`
	}
	if len(secrets) > 0 && json.Unmarshal(secrets, &secret) != nil {
		return c, errors.New("固件存储密钥无效")
	}
	c.Secret = secret.Value
	return c, nil
}

func (f *OTAFiles) Apply(value, secrets json.RawMessage, revision int64) error {
	if revision <= f.current.Load().revision {
		return nil
	}
	b := f.fallback
	if revision > 0 {
		c, err := resolveOTAConfig(value, secrets)
		if err != nil {
			return err
		}
		b, err = newOTABucket(c)
		if err != nil {
			return err
		}
		b.revision = revision
	}
	for current := f.current.Load(); current.revision < revision; current = f.current.Load() {
		if f.current.CompareAndSwap(current, b) {
			break
		}
	}
	return nil
}

func (t *ConfigTester) testOTAStorage(ctx context.Context, input ConfigTestInput) (ConfigTestResult, error) {
	value, err := parseOTAConfig(input.Value)
	if err != nil {
		return ConfigTestResult{}, err
	}
	if !value.Enabled {
		return ConfigTestResult{Kind: "ota_storage", Message: "固件直传已关闭"}, nil
	}
	secrets := input.Secrets
	if !input.SecretsProvided {
		saved, stored, _, err := t.configs.Resolved(ctx, "system", "ota.storage", "global", "")
		if err != nil {
			return ConfigTestResult{}, errors.New("无法读取已发布的存储配置")
		}
		old, err := parseOTAConfig(saved)
		if err != nil || old.Endpoint != value.Endpoint || old.AccessID != value.AccessID {
			return ConfigTestResult{}, errors.New("更换存储服务或账号时须重新填写访问密钥")
		}
		secrets = stored
	}
	cfg, err := resolveOTAConfig(input.Value, secrets)
	if err != nil {
		return ConfigTestResult{}, err
	}
	bucket, err := newOTABucket(cfg)
	if err != nil {
		return ConfigTestResult{}, err
	}
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if !bucket.probeWrite(probe, t.trustedOTAOrigin) {
		return ConfigTestResult{}, &configConnectionTestError{cause: errors.New("无法写入固件存储前缀，请检查区域、凭证和写入权限")}
	}
	return ConfigTestResult{Kind: "ota_storage", Message: "固件存储前缀写入成功"}, nil
}

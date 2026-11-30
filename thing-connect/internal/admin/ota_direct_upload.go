package admin

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"

	"thing-connect/internal/ota"
)

type firmwareForm struct {
	Action      string            `json:"action"`
	Fields      map[string]string `json:"fields"`
	DownloadURL string            `json:"download_url"`
}

func (b *otaBucket) prepare(ctx context.Context, name string, size int64, sha string) (firmwareForm, error) {
	if !b.cfg.Enabled {
		return firmwareForm{}, ErrOTAStorageDisabled
	}
	digest, err := hex.DecodeString(sha)
	ext := strings.ToLower(path.Ext(name))
	if err != nil || len(digest) != sha256.Size || !validFirmwareExtension(ext) || size < 1 || size > b.cfg.Max {
		return firmwareForm{}, ota.ErrInvalid
	}
	key := path.Join(strings.Trim(b.cfg.Prefix, "/"), uuid.NewString()+ext)
	form, err := b.postPolicy(ctx, key, size, digest, false)
	if err != nil {
		return firmwareForm{}, err
	}
	form.DownloadURL, err = url.JoinPath(b.cfg.PublicURL, (&url.URL{Path: key}).EscapedPath())
	return form, err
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
	endpoint, _ := url.Parse(b.cfg.Endpoint)
	if !b.cfg.PathStyle || isAliyunOSS(endpoint) {
		endpoint.Host = b.cfg.Bucket + "." + endpoint.Host
	}
	return endpoint.Scheme + "://" + endpoint.Host
}

func (b *otaBucket) probeWrite(ctx context.Context) bool {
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, form.Action, &body)
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300
}

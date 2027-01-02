// Package userclient calls the private user-server API from Admin.
package userclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"thing-connect/internal/admin"
)

type unbinder struct {
	endpoint, key string
	client        *http.Client
}

func NewUnbinder(base, key string) (admin.Unbinder, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.TrimSpace(key) == "" {
		return nil, errors.New("请检查用户服务内网地址和内部密钥")
	}
	return &unbinder{
		endpoint: strings.TrimRight(base, "/") + "/v1/internal/devices/force-unbind",
		key:      key,
		client:   &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (u *unbinder) ForceUnbind(ctx context.Context, deviceID string, expectedUserID int64) (admin.ForceUnbindResult, error) {
	var zero admin.ForceUnbindResult
	body, err := json.Marshal(map[string]any{"device_id": deviceID, "expected_user_id": expectedUserID})
	if err != nil {
		return zero, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.endpoint, bytes.NewReader(body))
	if err != nil {
		return zero, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Key", u.key)
	resp, err := u.client.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return zero, admin.ErrNotFound
	case http.StatusConflict:
		return zero, admin.ErrConflict
	case http.StatusOK:
	default:
		return zero, errors.New("用户服务解绑请求失败")
	}
	var result struct {
		Code int                     `json:"code"`
		Data admin.ForceUnbindResult `json:"data"`
	}
	const maxResponse = 4096
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse || json.Unmarshal(raw, &result) != nil || result.Code != 200 {
		return zero, errors.New("用户服务解绑响应无效")
	}
	return result.Data, nil
}

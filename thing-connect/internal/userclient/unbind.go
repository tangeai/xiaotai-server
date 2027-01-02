// Package userclient calls the private user-server API from Admin.
package userclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"thing-connect/internal/admin"
)

const maxResponse = 4096

type unbinder struct {
	endpoint, key string
	client        *http.Client
}

func NewUnbinder(base, key string) (admin.Unbinder, error) {
	if !admin.ValidInternalURL(base) || strings.TrimSpace(key) == "" {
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
		// Transport errors may include server-controlled text (e.g. Location).
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return zero, context.DeadlineExceeded
		case errors.Is(err, context.Canceled):
			return zero, context.Canceled
		default:
			return zero, fmt.Errorf("用户服务解绑请求传输失败 (%T)", errors.Unwrap(err))
		}
	}
	defer resp.Body.Close()
	bodyReader := io.LimitReader(resp.Body, maxResponse+1)
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNotFound, http.StatusConflict:
	default:
		_, _ = io.Copy(io.Discard, bodyReader)
		return zero, fmt.Errorf("用户服务解绑请求失败 (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		Code int                     `json:"code"`
		Data admin.ForceUnbindResult `json:"data"`
	}
	raw, err := io.ReadAll(bodyReader)
	if err != nil || len(raw) > maxResponse || json.Unmarshal(raw, &result) != nil || result.Code != resp.StatusCode {
		return zero, fmt.Errorf("用户服务解绑响应无效 (HTTP %d)", resp.StatusCode)
	}
	switch resp.StatusCode {
	case http.StatusNotFound:
		return zero, admin.ErrNotFound
	case http.StatusConflict:
		return zero, admin.ErrConflict
	default:
		return result.Data, nil
	}
}

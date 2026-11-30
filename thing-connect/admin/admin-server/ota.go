package main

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

	"thing-connect/internal/ota"
)

type deviceOTANotifier struct {
	url, key string
	client   *http.Client
}

func newDeviceOTANotifier(base, key string) (*deviceOTANotifier, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("设备服务内网地址无效")
	}
	return &deviceOTANotifier{strings.TrimRight(base, "/") + "/v1/internal/ota/notify-check", key, &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (n *deviceOTANotifier) Notify(ctx context.Context, id string) error {
	raw, _ := json.Marshal(map[string]string{"device_id": id})
	req, err := http.NewRequestWithContext(ctx, "POST", n.url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Key", n.key)
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var result struct {
		Code int `json:"code"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result); err != nil {
		return err
	}
	switch result.Code {
	case 200:
		if resp.StatusCode == 200 {
			return nil
		}
	case 6006:
		return ota.ErrUnbound
	case 6002:
		return ota.ErrOffline
	case 5001:
		return ota.ErrTimeout
	}
	return errors.New("设备通知请求失败")
}

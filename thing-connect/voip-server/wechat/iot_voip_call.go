package wechat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

type iotVoipCallResp struct {
	Errcode int    `json:"errcode"`
	Errmsg  string `json:"errmsg"`
}

// OutgoingCallPayload attaches the server-owned correlation fields to the
// exact call being sent to WeChat. Non-object custom content is kept as text.
func OutgoingCallPayload(custom, callID, deviceID, openID, roomType string, shared bool) (string, error) {
	payload := make(map[string]json.RawMessage)
	if strings.TrimSpace(custom) != "" {
		if err := json.Unmarshal([]byte(custom), &payload); err != nil || payload == nil {
			encoded, err := json.Marshal(custom)
			if err != nil {
				return "", err
			}
			payload = map[string]json.RawMessage{"custom_payload": encoded}
		}
	}
	for key, value := range map[string]string{"id": callID, "from": deviceID, "to": openID, "room_type": roomType} {
		encoded, err := json.Marshal(value)
		if err != nil {
			return "", err
		}
		payload[key] = encoded
	}
	delete(payload, "device_share_call")
	if shared {
		payload["device_share_call"] = json.RawMessage("true")
	}
	encoded, err := json.Marshal(payload)
	return string(encoded), err
}

func parseIotVoipCallResponse(statusCode int, body []byte) error {
	var r iotVoipCallResp
	if err := json.Unmarshal(body, &r); err != nil {
		return fmt.Errorf("wechat response: %w", err)
	}
	if r.Errcode != 0 {
		return &APIError{Errcode: r.Errcode, Errmsg: r.Errmsg}
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("wechat HTTP %d: %s", statusCode, string(body))
	}
	return nil
}

// IotVoipCall 调用微信 iot/voip/call，由 App 端触发呼叫设备。
func IotVoipCall(ctx context.Context, accessToken string, payload map[string]any) error {
	if accessToken == "" {
		return fmt.Errorf("access_token is required")
	}
	urlStr := fmt.Sprintf("https://api.weixin.qq.com/wxa/business/iot/voip/call?access_token=%s", accessToken)
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	slog.DebugContext(ctx, "wechat iot/voip/call req", "body_bytes", len(body))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, urlStr, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("wechat iot/voip/call transport (timeout=%t)", ctx.Err() != nil)
	}
	defer res.Body.Close()
	respBody, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	slog.DebugContext(ctx, "wechat iot/voip/call resp", "status", res.StatusCode, "body", string(respBody))
	if err := parseIotVoipCallResponse(res.StatusCode, respBody); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			slog.WarnContext(ctx, "wechat iot/voip/call errcode",
				"errcode", apiErr.Errcode, "errmsg", apiErr.Errmsg)
		}
		return err
	}
	slog.InfoContext(ctx, "wechat iot/voip/call ok", "openid", payload["openid"])
	return nil
}

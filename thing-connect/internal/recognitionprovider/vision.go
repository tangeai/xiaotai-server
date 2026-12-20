package recognitionprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	r "thing-connect/internal/recognition"
)

var _ r.VisionProvider = (*Client)(nil)

// visionConfig routes AI 识图 to its dedicated endpoint and key when configured,
// otherwise to the main OpenAI-compatible model configuration.
func visionConfig(cfg r.Config) r.Config {
	cfg.BaseURL = cfg.EffectiveVisionBaseURL()
	cfg.APIKey = cfg.EffectiveVisionAPIKey()
	return cfg
}

// AnalyzeImages sends every image of the batch in one OpenAI-compatible
// chat/completions request. Images are referenced by short-lived signed URLs;
// the URLs are never logged and never appear in returned errors.
func (c *Client) AnalyzeImages(ctx context.Context, cfg r.Config, req r.VisionRequest) (json.RawMessage, r.CallUsage, error) {
	if len(req.Images) == 0 {
		return nil, r.CallUsage{}, r.ErrInvalid
	}
	cfg = visionConfig(cfg)
	content := make([]map[string]any, 0, 1+2*len(req.Images))
	content = append(content, map[string]any{"type": "text", "text": r.BuildVisionUserText(req)})
	for i, img := range req.Images {
		content = append(content,
			map[string]any{"type": "text", "text": fmt.Sprintf("第 %d 张图片：", i+1)},
			map[string]any{"type": "image_url", "image_url": map[string]string{"url": img.URL}},
		)
	}
	body := map[string]any{
		"model":           req.Model,
		"enable_thinking": false,
		"max_tokens":      req.MaxOutputTokens,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []map[string]any{
			{"role": "system", "content": r.BuildVisionSystemPrompt(req)},
			{"role": "user", "content": content},
		},
	}
	raw, u, err := c.postChat(ctx, cfg, body)
	if errors.Is(err, errResponseFormatRejected) {
		// Some multimodal models do not accept response_format; the prompt already
		// demands pure JSON, and a rejected request was never billed, so retry once.
		delete(body, "response_format")
		raw, u, err = c.postChat(ctx, cfg, body)
		if errors.Is(err, errResponseFormatRejected) {
			err = r.ErrProviderRejected
		}
	}
	if err != nil {
		return nil, u, err
	}
	u.Model = req.Model
	return raw, u, nil
}

// RepairVisionOutput asks the model to correct its own malformed answer using
// text only; the images are deliberately not sent again.
func (c *Client) RepairVisionOutput(ctx context.Context, cfg r.Config, req r.VisionRequest, badOutput []byte, validationErr string) (json.RawMessage, r.CallUsage, error) {
	system, user := r.BuildVisionRepairPrompt(req, badOutput, validationErr)
	maxTokens := req.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = r.DefaultVisionMaxOutputTokens
	}
	return c.callChatJSON(ctx, visionConfig(cfg), req.Model, system, user, maxTokens)
}

type sentinelError string

func (e sentinelError) Error() string { return string(e) }

const errResponseFormatRejected = sentinelError("response_format rejected")

func (c *Client) postChat(ctx context.Context, cfg r.Config, body map[string]any) (json.RawMessage, r.CallUsage, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, r.CallUsage{}, r.ErrInvalid
	}
	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, r.CallUsage{}, r.ErrProviderRejected
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)

	httpClient := *c.HTTP
	httpClient.Timeout = 0 // The stage context owns the deadline.
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, r.CallUsage{}, r.ErrUnavailable
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, r.CallUsage{}, r.ErrRateLimited
	case resp.StatusCode == http.StatusBadRequest:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if _, has := body["response_format"]; has && bytes.Contains(bytes.ToLower(b), []byte("response_format")) {
			return nil, r.CallUsage{}, errResponseFormatRejected
		}
		return nil, r.CallUsage{}, r.ErrProviderRejected
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return nil, r.CallUsage{}, r.ErrProviderRejected
	case resp.StatusCode != http.StatusOK:
		return nil, r.CallUsage{}, r.ErrUnavailable
	}
	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return nil, r.CallUsage{}, r.ErrUnavailable
	}
	var reply struct {
		ID      string `json:"id"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
		Usage json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(rawBody, &reply); err != nil {
		return nil, r.CallUsage{}, fmt.Errorf("%w: decode chat completion envelope", r.ErrInvalid)
	}
	u := usage(reply.Usage, reply.ID)
	if len(reply.Choices) != 1 {
		return nil, u, fmt.Errorf("%w: choices count=%d", r.ErrInvalid, len(reply.Choices))
	}
	if reply.Choices[0].Finish != "stop" {
		return nil, u, fmt.Errorf("%w: finish_reason=%q", r.ErrInvalid, reply.Choices[0].Finish)
	}
	return json.RawMessage(strings.TrimSpace(reply.Choices[0].Message.Content)), u, nil
}

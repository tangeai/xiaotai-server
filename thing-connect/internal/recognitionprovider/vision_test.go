package recognitionprovider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	r "thing-connect/internal/recognition"
)

func visionReq() r.VisionRequest {
	return r.VisionRequest{
		Model:    "qwen3-vl-plus",
		Prompt:   "回答用户问题",
		Question: "桌上有什么？",
		Trigger:  r.TriggerVoice,
		Context:  r.ImageContext{ReceivedAt: time.Date(2026, 12, 19, 7, 30, 0, 0, time.UTC), DeviceName: "客厅"},
		Output: r.FormatSpec{Title: "t", Fields: []r.Field{
			{Column: r.Column{Key: "answer", Label: "回答"}, Type: "text"},
		}},
		MaxOutputTokens: 2048,
		Images: []r.VisionImageInput{
			{Seq: 1, URL: "https://oss.example.com/a.jpg?sig=AAA"},
			{Seq: 2, URL: "https://oss.example.com/b.png?sig=BBB"},
			{Seq: 3, URL: "https://oss.example.com/c.webp?sig=CCC"},
		},
	}
}

func chatReply(content, finish string) string {
	b, _ := json.Marshal(map[string]any{
		"id":      "chatcmpl-1",
		"choices": []map[string]any{{"message": map[string]string{"content": content}, "finish_reason": finish}},
		"usage":   map[string]int{"prompt_tokens": 1500, "completion_tokens": 120, "total_tokens": 1620},
	})
	return string(b)
}

func TestAnalyzeImagesSendsOrderedImageURLBlocks(t *testing.T) {
	var got map[string]any
	var auth, target string
	c := &Client{HTTP: &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		auth, target = req.Header.Get("Authorization"), req.URL.String()
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &got)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(chatReply(`{"summary":"ok"}`, "stop"))), Header: make(http.Header)}, nil
	})}}
	cfg := r.DefaultConfig()
	cfg.APIKey = "main-key"
	raw, u, err := c.AnalyzeImages(context.Background(), cfg, visionReq())
	if err != nil || string(raw) != `{"summary":"ok"}` {
		t.Fatalf("raw=%s err=%v", raw, err)
	}
	if auth != "Bearer main-key" || !strings.HasSuffix(target, "/compatible-mode/v1/chat/completions") {
		t.Fatalf("auth=%q target=%q", auth, target)
	}
	if got["model"] != "qwen3-vl-plus" || got["max_tokens"].(float64) != 2048 {
		t.Fatalf("body: %+v", got)
	}
	msgs := got["messages"].([]any)
	if msgs[0].(map[string]any)["role"] != "system" {
		t.Fatal("system message first")
	}
	system := msgs[0].(map[string]any)["content"].(string)
	if !strings.Contains(system, "回答用户问题") || !strings.Contains(system, "2026-12-19 15:30:00") || !strings.Contains(system, "speech_text") {
		t.Fatalf("system prompt: %s", system)
	}
	parts := msgs[1].(map[string]any)["content"].([]any)
	var urls []string
	for _, p := range parts {
		m := p.(map[string]any)
		if m["type"] == "image_url" {
			urls = append(urls, m["image_url"].(map[string]any)["url"].(string))
		}
	}
	if len(urls) != 3 || !strings.Contains(urls[0], "a.jpg") || !strings.Contains(urls[1], "b.png") || !strings.Contains(urls[2], "c.webp") {
		t.Fatalf("image order: %v", urls)
	}
	if !strings.Contains(parts[0].(map[string]any)["text"].(string), "桌上有什么？") {
		t.Fatal("question must reach the model")
	}
	if u.Input == nil || *u.Input != 1500 || u.Output == nil || *u.Output != 120 || u.ProviderID != "chatcmpl-1" || u.Model != "qwen3-vl-plus" {
		t.Fatalf("usage: %+v", u)
	}
	if got["response_format"] == nil {
		t.Fatal("json_object requested by default")
	}
}

func TestAnalyzeImagesUsesDedicatedEndpointAndKey(t *testing.T) {
	var auth, host string
	c := &Client{HTTP: &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		auth, host = req.Header.Get("Authorization"), req.URL.Host
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(chatReply("{}", "stop"))), Header: make(http.Header)}, nil
	})}}
	cfg := r.DefaultConfig()
	cfg.APIKey = "main-key"
	cfg.VisionAPIKey = "vision-key"
	cfg.VisionBaseURL = "https://vl.example.com/v1"
	if _, _, err := c.AnalyzeImages(context.Background(), cfg, visionReq()); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer vision-key" || host != "vl.example.com" {
		t.Fatalf("auth=%q host=%q", auth, host)
	}
}

func TestAnalyzeImagesMapsUpstreamFailures(t *testing.T) {
	cases := []struct {
		status int
		body   string
		finish string
		want   error
	}{
		{429, `{}`, "", r.ErrRateLimited},
		{401, `{"error":"bad key"}`, "", r.ErrProviderRejected},
		{400, `{"error":"image url unreachable"}`, "", r.ErrProviderRejected},
		{500, `{}`, "", r.ErrUnavailable},
		{200, chatReply("{}", "length"), "", r.ErrInvalid},
		{200, `not json`, "", r.ErrInvalid},
	}
	for _, c := range cases {
		cl := &Client{HTTP: &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: c.status, Body: io.NopCloser(strings.NewReader(c.body)), Header: make(http.Header)}, nil
		})}}
		cfg := r.DefaultConfig()
		cfg.APIKey = "k"
		_, _, err := cl.AnalyzeImages(context.Background(), cfg, visionReq())
		if !errors.Is(err, c.want) {
			t.Errorf("status %d: want %v got %v", c.status, c.want, err)
		}
		if err != nil && (strings.Contains(err.Error(), "oss.example.com") || strings.Contains(err.Error(), "sig=")) {
			t.Errorf("signed URL leaked in error: %v", err)
		}
	}
	// A transport failure is reported as unavailable so the stage becomes unknown.
	cl := &Client{HTTP: &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("boom https://oss.example.com/a.jpg?sig=AAA")
	})}}
	cfg := r.DefaultConfig()
	cfg.APIKey = "k"
	if _, _, err := cl.AnalyzeImages(context.Background(), cfg, visionReq()); !errors.Is(err, r.ErrUnavailable) || strings.Contains(err.Error(), "sig=") {
		t.Fatalf("transport: %v", err)
	}
}

func TestAnalyzeImagesRetriesOnceWithoutResponseFormatWhenRejected(t *testing.T) {
	calls := 0
	var second map[string]any
	c := &Client{HTTP: &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(req.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if calls == 1 {
			return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"response_format is not supported for this model"}}`)), Header: make(http.Header)}, nil
		}
		second = body
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(chatReply(`{"summary":"x"}`, "stop"))), Header: make(http.Header)}, nil
	})}}
	cfg := r.DefaultConfig()
	cfg.APIKey = "k"
	if _, _, err := c.AnalyzeImages(context.Background(), cfg, visionReq()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || second["response_format"] != nil {
		t.Fatalf("calls=%d second=%v", calls, second)
	}
}

func TestRepairVisionOutputIsTextOnly(t *testing.T) {
	var got map[string]any
	c := &Client{HTTP: &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &got)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(chatReply(`{"summary":"fixed"}`, "stop"))), Header: make(http.Header)}, nil
	})}}
	cfg := r.DefaultConfig()
	cfg.APIKey = "k"
	req := visionReq()
	fixed, u, err := c.RepairVisionOutput(context.Background(), cfg, req, []byte(`{"summary":"x","alarm":"none"}`), "alarm must be an object")
	if err != nil || string(fixed) != `{"summary":"fixed"}` || u.Model != "qwen3-vl-plus" {
		t.Fatalf("%s %v %+v", fixed, err, u)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "image_url") || strings.Contains(string(raw), "oss.example.com") {
		t.Fatalf("correction must not resend images: %s", raw)
	}
	if !strings.Contains(string(raw), "alarm must be an object") || !strings.Contains(string(raw), `\"alarm\":\"none\"`) {
		t.Fatalf("correction request lacks the failure context: %s", raw)
	}
}

// TestLiveImageRecognition is opt-in: it calls a billed multimodal model.
// RECOGNITION_IMAGE_URLS holds comma-separated HTTPS URLs reachable by the provider.
func TestLiveImageRecognition(t *testing.T) {
	if os.Getenv("RECOGNITION_IMAGE_LIVE_TEST") != "1" {
		t.Skip("set RECOGNITION_IMAGE_LIVE_TEST=1 to call the real multimodal model")
	}
	cfg := r.DefaultConfig()
	cfg.APIKey = os.Getenv("DASHSCOPE_API_KEY")
	if cfg.APIKey == "" {
		t.Fatal("DASHSCOPE_API_KEY is required")
	}
	rawURLs := strings.Split(os.Getenv("RECOGNITION_IMAGE_URLS"), ",")
	if len(rawURLs) == 0 || strings.TrimSpace(rawURLs[0]) == "" {
		t.Fatal("RECOGNITION_IMAGE_URLS is required")
	}
	scheme := r.DefaultImageScheme().Normalize()
	if m := os.Getenv("RECOGNITION_IMAGE_MODEL"); m != "" {
		scheme.Model = m
	}
	req := r.VisionRequest{
		Model: scheme.Model, Prompt: scheme.Prompt, Question: os.Getenv("RECOGNITION_IMAGE_QUESTION"), Trigger: r.TriggerManual,
		Context: r.ImageContext{ReceivedAt: time.Now()}, Output: scheme.Vision.OutputSchema, MaxOutputTokens: scheme.Vision.MaxOutputTokens,
	}
	for i, u := range rawURLs {
		req.Images = append(req.Images, r.VisionImageInput{Seq: i + 1, URL: strings.TrimSpace(u)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	raw, usage, err := New().AnalyzeImages(ctx, cfg, req)
	if err != nil {
		t.Fatalf("analysis failed: %v", err)
	}
	out, err := r.ParseVisionOutput(scheme.Vision.OutputSchema, raw, 0.8)
	if err != nil {
		t.Fatalf("model output violates the contract: %v\n%s", err, raw)
	}
	t.Logf("summary=%s alarm=%+v", out.Result.Summary, out.Result.AlarmInfo)
	if usage.Total != nil {
		t.Logf("total_tokens=%d", *usage.Total)
	}
}

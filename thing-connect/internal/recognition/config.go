package recognition

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"strings"
)

type Config struct {
	BaseURL    string `json:"base_url" yaml:"base_url"`
	ASRBaseURL string `json:"asr_base_url" yaml:"asr_base_url"`
	APIKey     string `json:"api_key,omitempty" yaml:"api_key"`
	ASRAPIKey  string `json:"asr_api_key,omitempty" yaml:"asr_api_key"`
	TTSURL     string `json:"tts_url" yaml:"tts_url"`
	TTSModel   string `json:"tts_model" yaml:"tts_model"`
	// VisionBaseURL and VisionAPIKey optionally point AI 识图 at a dedicated
	// OpenAI-compatible multimodal endpoint; empty values reuse BaseURL and APIKey.
	VisionBaseURL string `json:"vision_base_url" yaml:"vision_base_url"`
	VisionAPIKey  string `json:"vision_api_key,omitempty" yaml:"vision_api_key"`
}

func DefaultConfig() Config {
	return Config{
		BaseURL:    "https://dashscope.aliyuncs.com/compatible-mode/v1",
		ASRBaseURL: "https://dashscope.aliyuncs.com",
		TTSURL:     "https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation",
		TTSModel:   "qwen3-tts-flash",
	}
}

// EffectiveASRAPIKey returns the dedicated ASR API key when configured, or falls
// back to the primary Bailian API key.
func (c Config) EffectiveASRAPIKey() string {
	if k := strings.TrimSpace(c.ASRAPIKey); k != "" {
		return k
	}
	return strings.TrimSpace(c.APIKey)
}

// EffectiveVisionBaseURL returns the dedicated multimodal endpoint or BaseURL.
func (c Config) EffectiveVisionBaseURL() string {
	if u := strings.TrimSpace(c.VisionBaseURL); u != "" {
		return u
	}
	return c.BaseURL
}

// EffectiveVisionAPIKey returns the dedicated multimodal key or the main API key.
func (c Config) EffectiveVisionAPIKey() string {
	if k := strings.TrimSpace(c.VisionAPIKey); k != "" {
		return k
	}
	return strings.TrimSpace(c.APIKey)
}

func (c Config) Validate() error {
	urls := []string{c.BaseURL, c.ASRBaseURL, c.TTSURL}
	if strings.TrimSpace(c.VisionBaseURL) != "" {
		urls = append(urls, c.VisionBaseURL)
	}
	for _, raw := range urls {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return ErrInvalid
		}
	}
	if strings.TrimSpace(c.TTSModel) == "" || strings.ContainsAny(c.APIKey, "\r\n") || strings.ContainsAny(c.ASRAPIKey, "\r\n") || strings.ContainsAny(c.VisionAPIKey, "\r\n") {
		return ErrInvalid
	}
	return nil
}

func DecodeConfig(raw []byte) (Config, error) {
	c := Config{ASRBaseURL: DefaultConfig().ASRBaseURL}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil {
		return c, ErrInvalid
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return c, ErrInvalid
	}
	return c, c.Validate()
}

// ValidateScheme dispatches validation to the scheme's pipeline implementation.
func ValidateScheme(s Scheme) error {
	p, ok := PipelineFor(s.EffectivePipeline())
	if !ok {
		return ErrInvalid
	}
	return p.ValidateScheme(s)
}

// PublicScheme strips internal prompts and event label mappings before exposing
// scheme metadata to devices or end users.
func PublicScheme(s Scheme) Scheme {
	s = s.Normalize()
	s.Prompt = ""
	s.EventLabels = nil
	if s.Summary != nil {
		cp := *s.Summary
		cp.Prompt = ""
		s.Summary = &cp
	}
	return s
}

// GuestSelectable is about using a device, not the administrative privacy
// flag frozen in task snapshots. Meeting notes and image analysis are shared.
func (s Scheme) GuestSelectable() bool {
	return !s.OwnerOnly || s.EffectivePipeline() == PipelineAudioASRLLM || s.EffectivePipeline() == PipelineImageBatchLLM
}

// UserScheme exposes the same selection rule in the catalog and device policy.
func UserScheme(s Scheme) Scheme {
	s = PublicScheme(s)
	s.OwnerOnly = !s.GuestSelectable()
	return s
}

// DefaultMeetingScheme returns a ready-to-save template for an AI 会议纪要 scheme.
func DefaultMeetingScheme() Scheme {
	return Scheme{
		Name:             "AI 会议纪要",
		Description:      "长录音自动转写并生成结构化会议纪要，支持原声回放、逐字稿查阅与多格式导出",
		Pipeline:         PipelineAudioASRLLM,
		MediaType:        "audio",
		OwnerOnly:        true,
		OutputSchemaMode: OutputSchemaStructuredDoc,
		OutputMode:       "text",
		Limits: Limits{
			MaxFileBytes:    DefaultWAVMaxBytes,
			MaxAudioSeconds: 0,
			FormatLimits:    &FormatLimits{OGG: DefaultOGGMaxBytes, WAV: DefaultWAVMaxBytes},
		},
		ASR: &ASRConfig{
			Model:              "qwen-audio-3.1-asr-flash-filetrans",
			DiarizationEnabled: true,
		},
		Summary: &SummaryConfig{
			Enabled:       true,
			Model:         "qwen-plus",
			Prompt:        RichBriefPrompt,
			OutputSchema:  DefaultRichBriefFormat(),
			MaxInputBytes: 262144,
		},
		Capabilities: &SchemeCapabilities{
			PlaybackEnabled:      true,
			DownloadAudioEnabled: true,
			ExportPDFEnabled:     true,
			ExportTextEnabled:    true,
		},
		Retention: &RetentionConfig{
			MediaDays:  30,
			ResultDays: 90,
		},
	}
}

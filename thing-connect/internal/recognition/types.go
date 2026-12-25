// Package recognition owns versioned media analysis, multi-pipeline asynchronous jobs,
// private object media retention, and structured output policy.
package recognition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"
)

var (
	ErrInvalid          = errors.New("识别参数无效")
	ErrUnbound          = errors.New("设备已解绑或重置")
	ErrForbidden        = errors.New("无权访问设备")
	ErrDisabled         = errors.New("设备识别未启用")
	ErrQuota            = errors.New("本月识别额度已用完")
	ErrConflict         = errors.New("配置或请求已变更")
	ErrUnavailable      = errors.New("识别服务暂不可用")
	ErrNotFound         = errors.New("识别记录不存在")
	ErrStorageDisabled  = errors.New("请先配置 AI 识别私有对象存储")
	ErrTooLarge         = errors.New("上传文件超过大小上限")
	ErrUnsupportedMedia = errors.New("不支持的音频或媒体格式")
	ErrDamagedMedia     = errors.New("媒体文件损坏或无法解码")
	ErrRateLimited      = errors.New("模型服务限流")
	ErrProviderRejected = errors.New("上游模型服务拒绝请求")
	ErrMediaUnavailable = errors.New("该记录的原声或逐字稿已清理或不可用，无法重新识别")
)

const (
	MaxUploadBytes             int64 = 6 << 20
	GatewayMaxUploadBytes      int64 = 25 << 20
	MaxBatchMediaBytes         int64 = 24 << 20
	DefaultDirectMaxBytes      int64 = 5 << 20
	DefaultDirectMaxSeconds          = 60
	DefaultOGGMaxBytes         int64 = 8 << 20
	DefaultWAVMaxBytes         int64 = 24 << 20
	DefaultMonthlyLimit        int64 = 100
	DefaultMonthlyAudioSeconds int64 = 36000
	MaxTypes                         = 8

	PipelineAudioDirect   = "audio_direct"
	PipelineAudioASRLLM   = "audio_asr_llm"
	PipelineImageBatchLLM = "image_batch_llm"

	OutputSchemaStandardAlert = "standard_alert"
	OutputSchemaStructuredDoc = "structured_doc"

	MediaRoleSource   = "source"
	MediaRoleTTSAudio = "tts_audio"
)

type Actor struct {
	UserID   int64
	DeviceID string
}

type FormatLimits struct {
	OGG int64 `json:"ogg,omitempty"`
	WAV int64 `json:"wav,omitempty"`
}

type Limits struct {
	MaxFileBytes    int64         `json:"max_file_bytes"`
	MaxAudioSeconds int           `json:"max_audio_seconds"`
	FormatLimits    *FormatLimits `json:"format_limits,omitempty"`
	MaxBatchFiles   int           `json:"max_batch_files,omitempty"`
	MaxBatchBytes   int64         `json:"max_batch_bytes,omitempty"`
}

type ASRConfig struct {
	Model              string `json:"model"`
	DiarizationEnabled bool   `json:"diarization_enabled"`
}

type SummaryConfig struct {
	Enabled       bool       `json:"enabled"`
	Model         string     `json:"model"`
	Prompt        string     `json:"prompt,omitempty"`
	OutputSchema  FormatSpec `json:"output_schema"`
	MaxInputBytes int        `json:"max_input_bytes"`
}

type SchemeCapabilities struct {
	PlaybackEnabled      bool `json:"playback_enabled"`
	DownloadAudioEnabled bool `json:"download_audio_enabled"`
	ExportPDFEnabled     bool `json:"export_pdf_enabled"`
	ExportTextEnabled    bool `json:"export_text_enabled"`
	// ViewMediaEnabled and DownloadMediaEnabled gate original images
	// (image_batch_llm); audio keeps the playback/download flags above.
	ViewMediaEnabled     bool `json:"view_media_enabled,omitempty"`
	DownloadMediaEnabled bool `json:"download_media_enabled,omitempty"`
}

type RetentionConfig struct {
	MediaDays  int `json:"media_days"`
	ResultDays int `json:"result_days"`
}

type Scheme struct {
	EventLabels      map[string][]string `json:"event_labels,omitempty"`
	ID               string              `json:"scheme_id"`
	Version          int64               `json:"scheme_version"`
	Revision         int64               `json:"revision"`
	Name             string              `json:"name"`
	Description      string              `json:"description"`
	Pipeline         string              `json:"pipeline,omitempty"`
	MediaType        string              `json:"media_type"`
	OwnerOnly        bool                `json:"owner_only,omitempty"`
	OutputSchemaMode string              `json:"output_schema_mode,omitempty"`
	Model            string              `json:"model"`
	Prompt           string              `json:"prompt,omitempty"`
	OutputMode       string              `json:"output_mode"`
	Voice            string              `json:"voice"`
	Limits           Limits              `json:"limits"`
	ASR              *ASRConfig          `json:"asr,omitempty"`
	Summary          *SummaryConfig      `json:"summary,omitempty"`
	Capabilities     *SchemeCapabilities `json:"capabilities,omitempty"`
	Retention        *RetentionConfig    `json:"retention,omitempty"`
	Vision           *VisionConfig       `json:"vision,omitempty"`
	Enabled          bool                `json:"enabled"`
}

// EffectivePipeline returns the scheme's pipeline, defaulting legacy rows to audio_direct.
func (s Scheme) EffectivePipeline() string {
	if s.Pipeline == "" {
		return PipelineAudioDirect
	}
	return s.Pipeline
}

// EffectiveMediaType returns the scheme's media type, inferring from pipeline if absent.
func (s Scheme) EffectiveMediaType() string {
	if s.MediaType != "" {
		return s.MediaType
	}
	if s.EffectivePipeline() == PipelineImageBatchLLM {
		return "image"
	}
	return "audio"
}

// EffectiveRetention returns normalized retention settings for the scheme's pipeline.
func (s Scheme) EffectiveRetention() RetentionConfig {
	if s.Retention != nil {
		return *s.Retention
	}
	if s.EffectivePipeline() == PipelineAudioASRLLM || s.EffectivePipeline() == PipelineImageBatchLLM {
		return RetentionConfig{MediaDays: 30, ResultDays: 90}
	}
	return RetentionConfig{MediaDays: 0, ResultDays: 0}
}

// EffectiveCapabilities returns playback/download/export flags with safe defaults.
func (s Scheme) EffectiveCapabilities() SchemeCapabilities {
	if s.Capabilities != nil {
		return *s.Capabilities
	}
	if s.EffectivePipeline() == PipelineAudioASRLLM {
		return SchemeCapabilities{
			PlaybackEnabled:      true,
			DownloadAudioEnabled: true,
			ExportPDFEnabled:     true,
			ExportTextEnabled:    true,
		}
	}
	if s.EffectivePipeline() == PipelineImageBatchLLM {
		keep := s.EffectiveRetention().MediaDays > 0
		return SchemeCapabilities{ViewMediaEnabled: keep, DownloadMediaEnabled: keep}
	}
	return SchemeCapabilities{
		PlaybackEnabled:      s.EffectiveRetention().MediaDays > 0,
		DownloadAudioEnabled: s.EffectiveRetention().MediaDays > 0,
	}
}

// Normalize fills implicit defaults for legacy scheme JSON snapshots without
// mutating explicit settings.
func (s Scheme) Normalize() Scheme {
	s.Pipeline = s.EffectivePipeline()
	s.MediaType = s.EffectiveMediaType()
	if s.OutputSchemaMode == "" {
		if s.Pipeline == PipelineAudioASRLLM {
			s.OutputSchemaMode = OutputSchemaStructuredDoc
		} else {
			s.OutputSchemaMode = OutputSchemaStandardAlert
		}
	}
	if s.Pipeline == PipelineAudioASRLLM {
		if s.OutputMode == "" {
			s.OutputMode = "text"
		}
		if s.Limits.MaxFileBytes == 0 {
			s.Limits.MaxFileBytes = DefaultWAVMaxBytes
		}
		if s.Limits.FormatLimits == nil {
			s.Limits.FormatLimits = &FormatLimits{OGG: DefaultOGGMaxBytes, WAV: DefaultWAVMaxBytes}
		}
		if s.Capabilities == nil {
			c := s.EffectiveCapabilities()
			s.Capabilities = &c
		}
		if s.Retention == nil {
			r := s.EffectiveRetention()
			s.Retention = &r
		}
		// Keep meeting content redacted in the administration console and
		// protected from sharing history that predates the current grant.
		s.OwnerOnly = true
	}
	if s.Pipeline == PipelineImageBatchLLM {
		s = s.normalizeImage()
	}
	return s
}

// normalizeImage fills the image_batch_llm defaults without overriding explicit settings.
func (s Scheme) normalizeImage() Scheme {
	if s.OutputMode == "" {
		s.OutputMode = "text"
	}
	if s.Limits.MaxFileBytes == 0 {
		s.Limits.MaxFileBytes = DefaultImageFileBytes
	}
	if s.Limits.MaxBatchFiles == 0 {
		s.Limits.MaxBatchFiles = DefaultImageBatchFiles
	}
	if s.Limits.MaxBatchBytes == 0 {
		s.Limits.MaxBatchBytes = DefaultImageBatchBytes
	}
	if s.Capabilities == nil {
		c := s.EffectiveCapabilities()
		s.Capabilities = &c
	}
	if s.Retention == nil {
		r := s.EffectiveRetention()
		s.Retention = &r
	}
	v := VisionConfig{}
	if s.Vision != nil {
		v = *s.Vision
	}
	if v.BatchMode == "" {
		v.BatchMode = BatchModeSingle
	}
	if v.MaxOutputTokens == 0 {
		v.MaxOutputTokens = DefaultVisionMaxOutputTokens
	}
	if v.URLTTLSeconds == 0 {
		v.URLTTLSeconds = DefaultVisionURLTTLSeconds
	}
	if v.SchemaVersion == 0 {
		v.SchemaVersion = 1
	}
	if len(v.Formats) == 0 {
		v.Formats = []string{ContainerJPEG, ContainerPNG, ContainerWebP}
	}
	if v.CriticalMinConfidence == nil {
		c := DefaultCriticalMinConfidence
		v.CriticalMinConfidence = &c
	}
	s.Vision = &v
	return s
}

type Binding struct {
	ID      string `json:"scheme_id"`
	Version int64  `json:"scheme_version"`
}

type Policy struct {
	Enabled             bool      `json:"enabled"`
	Allowed             bool      `json:"allowed"`
	MonthlyLimit        int64     `json:"monthly_limit"`
	MonthlyAudioSeconds int64     `json:"monthly_audio_seconds"`
	MonthlyImageLimit   int64     `json:"monthly_image_limit"`
	Revision            int64     `json:"revision"`
	Schemes             []Binding `json:"schemes"`
}

func DefaultPolicy() Policy {
	return Policy{
		Allowed:             true,
		MonthlyLimit:        DefaultMonthlyLimit,
		MonthlyAudioSeconds: DefaultMonthlyAudioSeconds,
		MonthlyImageLimit:   DefaultMonthlyImageLimit,
		Schemes:             []Binding{},
	}
}

type Usage struct {
	Month         string `json:"month"`
	Used          int64  `json:"used"`
	AudioSeconds  int64  `json:"audio_seconds"`
	InputTokens   int64  `json:"input_tokens"`
	OutputTokens  int64  `json:"output_tokens"`
	Unknown       int64  `json:"unknown_calls"`
	TTSCharacters int64  `json:"tts_characters"`
	ASRCalls      int64  `json:"asr_calls,omitempty"`
	SummaryCalls  int64  `json:"summary_calls,omitempty"`
	ImageCount    int64  `json:"image_count"`
	VisionCalls   int64  `json:"vision_calls,omitempty"`
}

type AudioFormatSpec struct {
	Codec        string `json:"codec"`
	Container    string `json:"container"`
	SampleRateHz int    `json:"sample_rate_hz"`
	Channels     int    `json:"channels"`
	MaxFileBytes int64  `json:"max_file_bytes,omitempty"`
}

type ImageFormatSpec struct {
	Container     string `json:"container"`
	MaxFileBytes  int64  `json:"max_file_bytes,omitempty"`
	MaxBatchFiles int    `json:"max_batch_files,omitempty"`
	MaxBatchBytes int64  `json:"max_batch_bytes,omitempty"`
}

type DeviceCapabilities struct {
	Pipelines    []string          `json:"pipelines,omitempty"`
	AudioFormats []AudioFormatSpec `json:"audio_formats,omitempty"`
	ImageFormats []ImageFormatSpec `json:"image_formats,omitempty"`
	UpdatedAt    *time.Time        `json:"updated_at,omitempty"`
}

type NegotiateRequest struct {
	Pipelines    []string          `json:"pipelines"`
	AudioFormats []AudioFormatSpec `json:"audio_formats,omitempty"`
	ImageFormats []ImageFormatSpec `json:"image_formats,omitempty"`
}

type NegotiateSchemeRef struct {
	SchemeID      string `json:"scheme_id"`
	SchemeVersion int64  `json:"scheme_version"`
	Name          string `json:"name"`
}

type NegotiatePipelineResult struct {
	EffectiveEnabled bool                 `json:"effective_enabled"`
	Schemes          []NegotiateSchemeRef `json:"schemes"`
	Preferred        *AudioFormatSpec     `json:"preferred,omitempty"`
	Accepted         []AudioFormatSpec    `json:"accepted,omitempty"`
	AcceptedImages   []ImageFormatSpec    `json:"accepted_images,omitempty"`
}

type NegotiateResponse struct {
	ConfigRevision int64                              `json:"config_revision"`
	Pipelines      map[string]NegotiatePipelineResult `json:"pipelines"`
}

type PipelineState struct {
	EffectiveEnabled bool                 `json:"effective_enabled"`
	Schemes          []NegotiateSchemeRef `json:"schemes"`
	Limits           *Limits              `json:"upload_limits,omitempty"`
	Preferred        *AudioFormatSpec     `json:"preferred,omitempty"`
	Accepted         []AudioFormatSpec    `json:"accepted,omitempty"`
	AcceptedImages   []ImageFormatSpec    `json:"accepted_images,omitempty"`
}

type State struct {
	Policy           Policy                   `json:"policy"`
	Schemes          []Scheme                 `json:"schemes"`
	Usage            Usage                    `json:"usage"`
	EffectiveEnabled bool                     `json:"effective_enabled"`
	Limits           Limits                   `json:"upload_limits"`
	Pipelines        map[string]PipelineState `json:"pipelines,omitempty"`
	Capabilities     *DeviceCapabilities      `json:"capabilities,omitempty"`
	IsOwner          bool                     `json:"is_owner"`
}

type Request struct {
	// RejectNew gates creation only; previously accepted requests remain replayable.
	RejectNew   bool
	ID          string
	Revision    int64
	SchemeID    string
	MediaType   string
	AudioFormat string
	Container   string
	SampleRate  int
	Channels    int
	Data        []byte
}

// LongUploadRequest carries a streaming upload (e.g. audio_asr_llm) whose payload
// resides in a temporary file on disk to avoid buffering up to 25 MiB in RAM.
type LongUploadRequest struct {
	ID          string
	Revision    int64
	SchemeID    string
	MediaType   string
	AudioFormat string
	Container   string
	SampleRate  int
	Channels    int
	File        *os.File
	FileBytes   int64
	SHA256      string
}

// Result is the delivered outcome of one item. Audio pipelines emit alarm as a
// boolean; image pipelines emit the full alarm object ({level,type,reason,confidence})
// plus speech_text. Alarm stays true when the image alarm level is warning or critical.
type Result struct {
	Summary    string         `json:"summary"`
	Alarm      bool           `json:"alarm"`
	Labels     []string       `json:"labels"`
	Details    map[string]any `json:"details"`
	SpeechText string         `json:"speech_text,omitempty"`
	AlarmInfo  *Alarm         `json:"-"`
}

type resultWire struct {
	Summary    string         `json:"summary"`
	Alarm      any            `json:"alarm"`
	Labels     []string       `json:"labels"`
	Details    map[string]any `json:"details"`
	SpeechText string         `json:"speech_text,omitempty"`
}

func (r Result) MarshalJSON() ([]byte, error) {
	w := resultWire{Summary: r.Summary, Alarm: r.Alarm, Labels: r.Labels, Details: r.Details, SpeechText: r.SpeechText}
	if r.AlarmInfo != nil {
		w.Alarm = r.AlarmInfo
	}
	return json.Marshal(w)
}

func (r *Result) UnmarshalJSON(b []byte) error {
	var w struct {
		Summary    string          `json:"summary"`
		Alarm      json.RawMessage `json:"alarm"`
		Labels     []string        `json:"labels"`
		Details    map[string]any  `json:"details"`
		SpeechText string          `json:"speech_text"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*r = Result{Summary: w.Summary, Labels: w.Labels, Details: w.Details, SpeechText: w.SpeechText}
	trimmed := bytes.TrimSpace(w.Alarm)
	switch {
	case len(trimmed) == 0 || string(trimmed) == "null":
	case trimmed[0] == '{':
		var a Alarm
		if err := json.Unmarshal(trimmed, &a); err != nil {
			return err
		}
		r.AlarmInfo = &a
		r.Alarm = a.Active()
	default:
		if err := json.Unmarshal(trimmed, &r.Alarm); err != nil {
			return err
		}
	}
	return nil
}

type Failure struct {
	Code    int    `json:"code"`
	Message string `json:"msg"`
}

type Speech struct {
	Status string   `json:"status"`
	URL    string   `json:"url,omitempty"`
	Format string   `json:"format,omitempty"`
	Error  *Failure `json:"error"`
}

type ASRStage struct {
	Status       string   `json:"status"`
	SegmentCount int      `json:"segment_count"`
	Diarization  bool     `json:"diarization"`
	Error        *Failure `json:"error"`
}

type SummaryStage struct {
	Status           string          `json:"status"`
	OutputSchema     *FormatSpec     `json:"output_schema,omitempty"`
	StructuredResult json.RawMessage `json:"structured_result,omitempty"`
	Reason           string          `json:"reason,omitempty"`
	Error            *Failure        `json:"error"`
}

type Item struct {
	Name          string        `json:"name"`
	OverallStatus string        `json:"overall_status"`
	ID            string        `json:"item_id"`
	Order         int           `json:"order"`
	SchemeID      string        `json:"scheme_id"`
	SchemeVersion int64         `json:"scheme_version"`
	Pipeline      string        `json:"pipeline,omitempty"`
	OutputMode    string        `json:"output_mode"`
	Status        string        `json:"status"`
	Result        *Result       `json:"result"`
	Error         *Failure      `json:"error"`
	ASR           *ASRStage     `json:"asr,omitempty"`
	SummaryStage  *SummaryStage `json:"summary_stage,omitempty"`
	Vision        *VisionStage  `json:"vision_stage,omitempty"`
	SchemaVersion int64         `json:"schema_version,omitempty"`
	Speech        Speech        `json:"speech"`
}

type Task struct {
	Cursor          int64      `json:"cursor,omitempty"`
	PublicID        string     `json:"public_id,omitempty"`
	ID              string     `json:"request_id"`
	DeviceID        string     `json:"device_id"`
	Pipeline        string     `json:"pipeline,omitempty"`
	PrimarySchemeID string     `json:"primary_scheme_id,omitempty"`
	MediaType       string     `json:"media_type,omitempty"`
	MediaCount      int        `json:"media_count,omitempty"`
	FileBytes       int64      `json:"file_bytes,omitempty"`
	DurationMS      int64      `json:"duration_ms,omitempty"`
	ResultExpiresAt *time.Time `json:"result_expires_at,omitempty"`
	Question        string     `json:"question,omitempty"`
	Trigger         string     `json:"trigger,omitempty"`
	Status          string     `json:"status"`
	Revision        int64      `json:"status_revision"`
	Results         []Item     `json:"results"`
	Error           *Failure   `json:"error"`
	CreatedAt       time.Time  `json:"created_at"`
}

type CallUsage struct {
	Model        string          `json:"model"`
	Input        *int64          `json:"input_tokens"`
	Output       *int64          `json:"output_tokens"`
	Total        *int64          `json:"total_tokens"`
	Characters   *int64          `json:"characters"`
	AudioSeconds *int64          `json:"audio_seconds,omitempty"`
	ProviderID   string          `json:"provider_request_id"`
	Raw          json.RawMessage `json:"usage,omitempty"`
}

type MediaRecord struct {
	ID           int64      `db:"id"`
	TaskID       int64      `db:"task_id"`
	Role         string     `db:"role"`
	ItemID       string     `db:"item_id"`
	Seq          int        `db:"seq"`
	MediaType    string     `db:"media_type"`
	Container    string     `db:"container"`
	Codec        string     `db:"codec"`
	MimeType     string     `db:"mime_type"`
	StorageScope string     `db:"storage_scope"`
	ObjectKey    string     `db:"object_key"`
	FileBytes    int64      `db:"file_bytes"`
	SHA256       string     `db:"sha256"`
	DurationMS   int64      `db:"duration_ms"`
	Width        int        `db:"width"`
	Height       int        `db:"height"`
	ExpiresAt    *time.Time `db:"expires_at"`
	PurgedAt     *time.Time `db:"purged_at"`
	CreatedAt    time.Time  `db:"created_at"`
}

type MediaView struct {
	MediaID    int64      `json:"media_id"`
	Role       string     `json:"role"`
	ItemID     string     `json:"item_id,omitempty"`
	Seq        int        `json:"seq"`
	MediaType  string     `json:"media_type"`
	Container  string     `json:"container"`
	Codec      string     `json:"codec,omitempty"`
	MimeType   string     `json:"mime_type"`
	FileBytes  int64      `json:"file_bytes"`
	DurationMS int64      `json:"duration_ms,omitempty"`
	Width      int        `json:"width,omitempty"`
	Height     int        `json:"height,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	Available  bool       `json:"available"`
}

type MediaURLResult struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	Filename  string    `json:"filename"`
	MimeType  string    `json:"mime_type"`
}

type TranscriptSegment struct {
	Seq       int    `json:"seq" db:"seq"`
	SpeakerID *int   `json:"speaker_id" db:"speaker_id"`
	StartMS   int64  `json:"start_ms" db:"start_ms"`
	EndMS     int64  `json:"end_ms" db:"end_ms"`
	Content   string `json:"content" db:"content"`
}

type RecordFilter struct {
	DeviceID      string
	Pipeline      string
	SchemeID      string
	Status        string
	MinDurationMS *int64
	MaxDurationMS *int64
	StartTime     *time.Time
	EndTime       *time.Time
	Cursor        int64
}

type RecordDetail struct {
	Task         Task               `json:"task"`
	Media        []MediaView        `json:"media"`
	Capabilities SchemeCapabilities `json:"capabilities"`
}

type ExportDocument struct {
	Filename    string
	ContentType string
	Data        []byte
}

type Work struct {
	TaskKey        int64
	PublicID       string
	DeviceID       string
	Pipeline       string
	ItemIndex      int
	Item           Item
	Scheme         Scheme
	Data           []byte
	Media          []MediaRecord
	Stage          string
	ExternalTaskID string
	Attempts       int
	CreatedAt      time.Time
	InternalResult *Result
	Segments       []TranscriptSegment
	Lease          string
	Question       string
	Trigger        string
	Context        ImageContext
}

type Completion struct {
	Work             Work
	Result           *Result
	Audio            []byte
	AudioMedia       *MediaRecord
	Segments         []TranscriptSegment
	StructuredResult json.RawMessage
	ExternalTaskID   string
	NextAt           *time.Time
	Requeue          bool
	Usage            CallUsage
	Failed           bool
	Unknown          bool
	FailReason       string
	FailMessage      string
	// Vision stage artifacts.
	RepairUsage     *CallUsage
	Repaired        bool
	AlarmDowngraded bool
	FallbackText    string
}

type Event struct {
	ID       int64
	DeviceID string
	Payload  []byte
	Lease    string
}

type ASRPollOutcome struct {
	TaskID   string
	Status   string // "processing" | "succeeded" | "failed" | "unknown"
	Segments []TranscriptSegment
	Usage    CallUsage
}

type Provider interface {
	Analyze(context.Context, Config, Scheme, []byte) (Result, CallUsage, error)
	Synthesize(context.Context, Config, Scheme, string) ([]byte, CallUsage, error)
}

// LongAudioProvider extends Provider with audio measurement, async ASR, LLM
// structured summarization, and document export (PDF/Markdown/PlainText).
type LongAudioProvider interface {
	MeasureAudio(ctx context.Context, file *os.File, format AudioFormatSpec) (int64, error)
	SubmitASR(ctx context.Context, cfg Config, model string, fileURL string, diarization bool) (string, error)
	PollASR(ctx context.Context, cfg Config, externalTaskID string) (ASRPollOutcome, error)
	Summarize(ctx context.Context, cfg Config, spec SummaryConfig, transcriptJSON []byte) (json.RawMessage, CallUsage, error)
	ExportDocument(ctx context.Context, format string, task Task, segments []TranscriptSegment) (ExportDocument, error)
}

type Notifier interface {
	Publish(context.Context, string, []byte) error
}

// NegotiateRuntime reports which server capabilities are configured right now.
type NegotiateRuntime struct {
	StorageEnabled bool
	// APIReady covers the audio pipelines (main and ASR keys); VisionReady the image pipeline.
	APIReady    bool
	VisionReady bool
}

// ImageBatchRequest is an unsanitized multi-image submission.
type ImageBatchRequest struct {
	ID       string
	Revision int64
	SchemeID string
	Question string
	Trigger  string
	Files    []RawImage
}

// ImageBatchPrepare is the validated batch handed to the store for reservation.
type ImageBatchPrepare struct {
	ID          string
	Revision    int64
	SchemeID    string
	Question    string
	Trigger     string
	Fingerprint string
	Uploads     []ImageUpload
}

// PrepareImageBatchResult holds the reserved task and one media row per image.
type PrepareImageBatchResult struct {
	TaskKey int64
	Task    Task
	Media   []MediaRecord
	Fresh   bool
}

// PrepareLongUploadResult holds the reserved task and media row while uploading to OSS.
type PrepareLongUploadResult struct {
	TaskKey int64
	Task    Task
	Media   MediaRecord
	Fresh   bool
}

// Store atomically checks ownership, versions and quota under the device lock.
// A lease expires to unknown, never to queued: upstream calls must not be repeated blindly.
type Store interface {
	CardPolicies(context.Context, int64, []string) (map[string]CardPolicy, error)
	State(context.Context, Actor, string) (State, error)
	SetSelection(context.Context, Actor, string, bool, []Binding, int64) (State, error)
	Types(context.Context) ([]Scheme, error)
	Submit(context.Context, Actor, string, Request, string) (Task, bool, error)
	Get(context.Context, Actor, string, string) (Task, error)
	List(context.Context, Actor, string, int64) ([]Task, error)
	Audio(context.Context, Actor, string, string, string) ([]byte, error)
	Claim(context.Context) (*Work, error)
	Complete(context.Context, Completion) error
	Recover(context.Context) error
	// ClaimEvents leases up to limit due notifications that no other worker
	// holds; claiming counts as a delivery attempt.
	ClaimEvents(ctx context.Context, limit int, lease time.Duration) ([]Event, error)
	// Deliver records the Broker result only while the event still carries its
	// Lease, so a worker whose lease ran out cannot overwrite a newer claim.
	Deliver(context.Context, Event, bool) (bool, error)
}

// UnifiedStore extends Store with unified multi-pipeline, OSS media, transcript,
// user record, and retention lifecycle persistence.
type UnifiedStore interface {
	Store
	Negotiate(ctx context.Context, actor Actor, deviceID string, req NegotiateRequest, runtime NegotiateRuntime) (NegotiateResponse, error)
	PrepareImageBatchUpload(ctx context.Context, actor Actor, deviceID string, req ImageBatchPrepare, storageScope string, keyPrefix string) (PrepareImageBatchResult, error)
	SubmitDirectWithMedia(ctx context.Context, actor Actor, deviceID string, req Request, hash string, media *MediaRecord) (Task, bool, error)
	PrepareLongUpload(ctx context.Context, actor Actor, deviceID string, req LongUploadRequest, durationMS int64, storageScope string, keyPrefix string) (PrepareLongUploadResult, error)
	FinalizeLongUpload(ctx context.Context, taskKey int64, success bool) (Task, error)
	AudioMedia(ctx context.Context, actor Actor, deviceID, requestID, itemID string) (*MediaRecord, []byte, error)
	DeviceSegments(ctx context.Context, actor Actor, deviceID, requestID string, cursor int) ([]TranscriptSegment, error)
	ClaimStagePool(ctx context.Context, pool string) (*Work, error)
	UserRecords(ctx context.Context, userID int64, filter RecordFilter) ([]Task, error)
	UserRecordDetail(ctx context.Context, userID int64, publicID string) (RecordDetail, error)
	UserRecordSegments(ctx context.Context, userID int64, publicID string, cursor int) ([]TranscriptSegment, error)
	UserRecordMedia(ctx context.Context, userID int64, publicID string, mediaID int64, disposition string) (MediaRecord, Task, SchemeCapabilities, error)
	UserRecordExport(ctx context.Context, userID int64, publicID string, format string) (Task, []TranscriptSegment, SchemeCapabilities, error)
	CleanStaleUploads(ctx context.Context) error
	CleanExpiredResults(ctx context.Context) error
	DueMediaPurge(ctx context.Context, storageScope string, limit int) ([]MediaRecord, error)
	MarkMediaPurged(ctx context.Context, mediaID int64, objectKey string) error
}

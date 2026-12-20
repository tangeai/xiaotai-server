package recognition

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"thing-connect/internal/objstore"
)

const (
	PoolFast  = "fast"
	PoolAsync = "async"

	maxASRPollWindow = 23 * time.Hour
)

// StageDeps carries runtime dependencies into Pipeline.Execute.
type StageDeps struct {
	Config   Config
	Provider Provider
	Long     LongAudioProvider
	Vision   VisionProvider
	Storage  *objstore.Client
	Now      func() time.Time
}

// Pipeline encapsulates per-scenario validation, stage progression, and stage execution.
type Pipeline interface {
	Name() string
	ValidateScheme(s Scheme) error
	NextStage(snap Snapshot, itemIdx int) string
	Execute(ctx context.Context, work Work, deps StageDeps) Completion
}

var registeredPipelines = map[string]Pipeline{
	PipelineAudioDirect:   audioDirectPipeline{},
	PipelineAudioASRLLM:   audioASRLLMPipeline{},
	PipelineImageBatchLLM: imageBatchLLMPipeline{},
}

// PipelineFor returns the Pipeline registered under name.
func PipelineFor(name string) (Pipeline, bool) {
	if name == "" {
		name = PipelineAudioDirect
	}
	p, ok := registeredPipelines[name]
	return p, ok
}

// StagePool classifies a stage into the fast worker pool or async long-task pool.
func StagePool(stage string) string {
	switch stage {
	case "asr_submit", "asr_poll":
		return PoolAsync
	case StageVision:
		return PoolVision
	default:
		return PoolFast
	}
}

func validateRetention(r *RetentionConfig) error {
	if r == nil {
		return nil
	}
	if r.MediaDays < 0 || r.MediaDays > 3650 || r.ResultDays < 0 || r.ResultDays > 3650 {
		return ErrInvalid
	}
	if r.ResultDays > 0 && r.ResultDays < r.MediaDays {
		return ErrInvalid
	}
	return nil
}

// audioDirectPipeline implements low-latency environmental sound detection (audio_direct).
type audioDirectPipeline struct{}

func (audioDirectPipeline) Name() string { return PipelineAudioDirect }

func (audioDirectPipeline) ValidateScheme(s Scheme) error {
	for kind, labels := range s.EventLabels {
		if kind != "crying" && kind != "quarrel" || len(labels) > 32 {
			return ErrInvalid
		}
		for _, label := range labels {
			if strings.TrimSpace(label) == "" || strings.TrimSpace(label) != label || len([]rune(label)) > 64 {
				return ErrInvalid
			}
		}
	}
	if strings.TrimSpace(s.Name) == "" || len([]rune(s.Name)) > 50 || len(s.Description) > 1000 ||
		s.EffectiveMediaType() != "audio" || strings.TrimSpace(s.Prompt) == "" || len(s.Prompt) > 8000 ||
		strings.TrimSpace(s.Model) == "" || len(s.Model) > 128 ||
		s.Limits.MaxFileBytes < 1 || s.Limits.MaxFileBytes > DefaultDirectMaxBytes ||
		s.Limits.MaxAudioSeconds < 1 || s.Limits.MaxAudioSeconds > DefaultDirectMaxSeconds {
		return ErrInvalid
	}
	if s.OutputMode != "text" && s.OutputMode != "audio" && s.OutputMode != "text_audio" {
		return ErrInvalid
	}
	if s.OutputMode != "text" && (strings.TrimSpace(s.Voice) == "" || len(s.Voice) > 128) {
		return ErrInvalid
	}
	return validateRetention(s.Retention)
}

func (audioDirectPipeline) NextStage(v Snapshot, i int) string {
	if v.Cancelled || v.Task.Status == "cancelled" || v.Task.Status == "unknown" {
		return ""
	}
	x := v.Task.Results[i]
	if x.Status == "queued" {
		return "analysis"
	}
	if x.Status == "succeeded" && x.Speech.Status == "pending" {
		return "tts"
	}
	return ""
}

func (audioDirectPipeline) Execute(ctx context.Context, w Work, deps StageDeps) Completion {
	done := Completion{Work: w}
	var err error
	if w.Stage == "analysis" {
		data := w.Data
		if len(data) == 0 && deps.Storage != nil && deps.Storage.Enabled() {
			for _, m := range w.Media {
				if m.Role == MediaRoleSource && m.ObjectKey != "" {
					data, err = deps.Storage.GetBytes(ctx, m.ObjectKey, DefaultDirectMaxBytes+1)
					break
				}
			}
		}
		if err == nil {
			var res Result
			res, done.Usage, err = deps.Provider.Analyze(ctx, deps.Config, w.Scheme, data)
			if err == nil {
				done.Result = &res
			}
		}
		done.Usage.Model = w.Scheme.Model
	} else {
		summary := ""
		if w.InternalResult != nil {
			summary = w.InternalResult.Summary
		}
		done.Audio, done.Usage, err = deps.Provider.Synthesize(ctx, deps.Config, w.Scheme, summary)
		done.Usage.Model = deps.Config.TTSModel
		if err == nil && deps.Storage != nil && deps.Storage.Enabled() && w.PublicID != "" {
			now := deps.Now().UTC()
			key := deps.Storage.Key(
				PipelineAudioDirect,
				now.Format("20060102"),
				w.DeviceID,
				w.PublicID,
				"tts",
				w.Item.ID+".wav",
			)
			if putErr := deps.Storage.Put(ctx, key, bytes.NewReader(done.Audio), int64(len(done.Audio)), "audio/wav"); putErr == nil {
				sum := sha256.Sum256(done.Audio)
				ret := w.Scheme.EffectiveRetention()
				var exp *time.Time
				if ret.ResultDays > 0 {
					t := now.Add(time.Duration(ret.ResultDays) * 24 * time.Hour)
					exp = &t
				}
				done.AudioMedia = &MediaRecord{
					TaskID:       w.TaskKey,
					Role:         MediaRoleTTSAudio,
					ItemID:       w.Item.ID,
					Seq:          1,
					MediaType:    "audio",
					Container:    "wav",
					Codec:        "pcm_s16le",
					MimeType:     "audio/wav",
					StorageScope: deps.Storage.Scope(),
					ObjectKey:    key,
					FileBytes:    int64(len(done.Audio)),
					SHA256:       hex.EncodeToString(sum[:]),
					DurationMS:   WAVDurationMS(done.Audio),
					ExpiresAt:    exp,
					CreatedAt:    now,
				}
				done.Audio = nil // Persisted in private OSS instead of MySQL MEDIUMBLOB.
			}
		}
	}
	done.Failed = err != nil
	done.Unknown = err != nil && !errors.Is(err, ErrInvalid)
	return done
}

// audioASRLLMPipeline implements long-audio meeting notes (audio_asr_llm).
type audioASRLLMPipeline struct{}

func (audioASRLLMPipeline) Name() string { return PipelineAudioASRLLM }

func (audioASRLLMPipeline) ValidateScheme(s Scheme) error {
	if strings.TrimSpace(s.Name) == "" || len([]rune(s.Name)) > 50 || len([]rune(s.Description)) > 300 ||
		s.EffectiveMediaType() != "audio" {
		return ErrInvalid
	}
	if s.OutputMode != "" && s.OutputMode != "text" {
		return ErrInvalid
	}
	// Duration limit is removed; enforce byte limits only.
	if s.Limits.MaxAudioSeconds != 0 {
		return ErrInvalid
	}
	if s.Limits.MaxFileBytes < 1 || s.Limits.MaxFileBytes > MaxBatchMediaBytes {
		return ErrInvalid
	}
	if s.Limits.FormatLimits != nil {
		fl := s.Limits.FormatLimits
		if fl.OGG < 0 || fl.WAV < 0 || (fl.OGG == 0 && fl.WAV == 0) ||
			fl.OGG > s.Limits.MaxFileBytes || fl.WAV > s.Limits.MaxFileBytes ||
			fl.OGG > MaxBatchMediaBytes || fl.WAV > MaxBatchMediaBytes {
			return ErrInvalid
		}
	}
	if s.ASR == nil || strings.TrimSpace(s.ASR.Model) == "" || len(s.ASR.Model) > 128 {
		return ErrInvalid
	}
	if s.Summary == nil {
		return ErrInvalid
	}
	if s.Summary.Enabled {
		if strings.TrimSpace(s.Summary.Model) == "" || len(s.Summary.Model) > 128 || !qwenModelName.MatchString(s.Summary.Model) {
			return ErrInvalid
		}
		if strings.TrimSpace(s.Summary.Prompt) == "" || len(s.Summary.Prompt) > 8000 {
			return ErrInvalid
		}
		if s.Summary.MaxInputBytes < 1024 || s.Summary.MaxInputBytes > 524288 {
			return ErrInvalid
		}
		if err := s.Summary.OutputSchema.Validate(); err != nil {
			return ErrInvalid
		}
	} else if s.Summary.OutputSchema.Title != "" || len(s.Summary.OutputSchema.Fields) > 0 {
		if err := s.Summary.OutputSchema.Validate(); err != nil {
			return ErrInvalid
		}
	}
	return validateRetention(s.Retention)
}

func (audioASRLLMPipeline) NextStage(v Snapshot, i int) string {
	if v.Cancelled || v.Task.Status == "cancelled" || v.Task.Status == "unknown" {
		return ""
	}
	x := v.Task.Results[i]
	if x.ASR == nil {
		return ""
	}
	switch x.ASR.Status {
	case "queued":
		return "asr_submit"
	case "polling":
		return "asr_poll"
	case "succeeded":
		if x.SummaryStage != nil && x.SummaryStage.Status == "queued" {
			return "summary"
		}
	}
	return ""
}

func (audioASRLLMPipeline) Execute(ctx context.Context, w Work, deps StageDeps) Completion {
	done := Completion{Work: w}
	now := deps.Now().UTC()
	if deps.Long == nil {
		done.Failed = true
		done.Unknown = true
		done.FailMessage = "会议纪要推理客户端未初始化"
		return done
	}

	switch w.Stage {
	case "asr_submit":
		if deps.Storage == nil || !deps.Storage.Enabled() {
			done.Failed = true
			done.Unknown = false
			done.FailMessage = ErrStorageDisabled.Error()
			return done
		}
		var source *MediaRecord
		for i := range w.Media {
			if w.Media[i].Role == MediaRoleSource && w.Media[i].ObjectKey != "" {
				source = &w.Media[i]
				break
			}
		}
		if source == nil {
			done.Failed = true
			done.Unknown = false
			done.FailMessage = "原始录音对象已缺失"
			return done
		}
		signedURL, _, err := deps.Storage.PresignGet(ctx, source.ObjectKey, deps.Storage.Config().ASRURLTTL(), "")
		if err != nil {
			done.Failed = true
			done.Unknown = false
			done.FailMessage = "生成录音转写访问链接失败"
			return done
		}
		model := "qwen-audio-3.1-asr-flash-filetrans"
		diarization := true
		if w.Scheme.ASR != nil {
			if strings.TrimSpace(w.Scheme.ASR.Model) != "" {
				model = w.Scheme.ASR.Model
			}
			diarization = w.Scheme.ASR.DiarizationEnabled
		}
		done.Usage.Model = model
		extID, err := deps.Long.SubmitASR(ctx, deps.Config, model, signedURL, diarization)
		if err != nil {
			done.Failed = true
			if errors.Is(err, ErrProviderRejected) {
				done.Unknown = false
				done.FailMessage = "语音转写服务拒绝该请求"
			} else {
				// Transport or ambiguous error after submit: mark unknown to prevent duplicate billing.
				done.Unknown = true
				done.FailMessage = "语音转写提交状态待确认，不会自动重复提交"
			}
			return done
		}
		next := now.Add(2 * time.Second)
		done.ExternalTaskID = extID
		done.NextAt = &next
		return done

	case "asr_poll":
		model := "qwen-audio-3.1-asr-flash-filetrans"
		if w.Scheme.ASR != nil && strings.TrimSpace(w.Scheme.ASR.Model) != "" {
			model = w.Scheme.ASR.Model
		}
		done.Usage.Model = model
		if !w.CreatedAt.IsZero() && now.Sub(w.CreatedAt) > maxASRPollWindow {
			done.Failed = true
			done.Unknown = true
			done.FailMessage = "语音转写等待超时，结果待确认"
			return done
		}
		outcome, err := deps.Long.PollASR(ctx, deps.Config, w.ExternalTaskID)
		if err != nil {
			if errors.Is(err, ErrProviderRejected) {
				done.Failed = true
				done.Unknown = false
				done.FailMessage = "语音转写任务查询被上游拒绝"
				return done
			}
			// Transient poll failure: retry with bounded exponential backoff up to 23h.
			next := now.Add(pollBackoff(w.Attempts))
			done.Requeue = true
			done.NextAt = &next
			return done
		}
		done.Usage = outcome.Usage
		done.Usage.Model = model
		switch outcome.Status {
		case "processing":
			next := now.Add(pollBackoff(w.Attempts))
			done.Requeue = true
			done.NextAt = &next
			return done
		case "succeeded":
			done.Segments = outcome.Segments
			return done
		case "failed":
			done.Failed = true
			done.Unknown = false
			done.FailMessage = "语音转写失败"
			return done
		default:
			done.Failed = true
			done.Unknown = true
			done.FailMessage = "语音转写状态异常，结果待确认"
			return done
		}

	case "summary":
		if w.Scheme.Summary == nil || !w.Scheme.Summary.Enabled {
			return done
		}
		spec := *w.Scheme.Summary
		done.Usage.Model = spec.Model
		if len(w.Segments) == 0 {
			done.Failed = true
			done.Unknown = false
			done.FailReason = "empty_transcript"
			done.FailMessage = "转写内容为空，无法生成会议纪要"
			return done
		}
		cleanedTranscript := CleanTranscriptForSummary(w.Segments)
		if cleanedTranscript == "" || len(cleanedTranscript) > spec.MaxInputBytes {
			done.Failed = true
			done.Unknown = false
			done.FailReason = "input_limit"
			done.FailMessage = "逐字稿超过总结输入长度上限，已保留完整逐字稿"
			return done
		}
		raw, usage, err := deps.Long.Summarize(ctx, deps.Config, spec, []byte(cleanedTranscript))
		done.Usage = usage
		done.Usage.Model = spec.Model
		var (
			normalized json.RawMessage
			normErr    error
		)
		if err == nil {
			normalized, normErr = spec.OutputSchema.NormalizeResult(raw)
		}
		switch {
		case errors.Is(err, ErrRateLimited) && w.Attempts < 3:
			delay := time.Duration(1<<max(0, w.Attempts)) * time.Second
			next := now.Add(delay)
			done.Requeue = true
			done.NextAt = &next
			return done
		case errors.Is(err, ErrProviderRejected) || errors.Is(err, ErrRateLimited):
			done.Failed = true
			done.Unknown = false
			done.FailReason = "provider_rejected"
			done.FailMessage = "会议纪要模型拒绝或限流，已保留完整逐字稿"
			return done
		case errors.Is(err, ErrInvalid) || normErr != nil:
			reasonErr := err
			if reasonErr == nil {
				reasonErr = normErr
			}
			slog.WarnContext(ctx, "recognition summary format invalid",
				"task_key", w.TaskKey,
				"model", spec.Model,
				"raw_bytes", len(raw),
				"reason", reasonErr.Error(),
			)
			done.Failed = true
			done.Unknown = false
			done.FailReason = "invalid_format"
			done.FailMessage = "会议纪要输出格式不符合模板要求，已保留完整逐字稿"
			return done
		case err != nil:
			done.Failed = true
			done.Unknown = true
			done.FailReason = "submission_uncertain"
			done.FailMessage = "会议纪要生成状态待确认，不会自动重复调用"
			return done
		default:
			preview := spec.OutputSchema.ExtractSummaryPreview(normalized)
			if preview == "" {
				preview = fmt.Sprintf("已完成转写（共 %d 句）并生成会议纪要", len(w.Segments))
			}
			done.StructuredResult = normalized
			done.Result = &Result{
				Summary: preview,
				Alarm:   false,
				Labels:  []string{},
				Details: map[string]any{},
			}
			return done
		}
	default:
		done.Failed = true
		done.Unknown = false
		return done
	}
}

func pollBackoff(attempts int) time.Duration {
	shift := attempts
	if shift < 0 {
		shift = 0
	}
	if shift > 5 {
		shift = 5
	}
	d := time.Duration(2<<shift) * time.Second
	if d > 64*time.Second {
		return 64 * time.Second
	}
	return d
}

// imageBatchLLMPipeline analyses a whole batch of images with one multimodal
// call (AI 识图). The host only understands the generic result shell; the
// scenario lives entirely in the scheme's prompt and output schema.
type imageBatchLLMPipeline struct{}

func (imageBatchLLMPipeline) Name() string { return PipelineImageBatchLLM }

func (imageBatchLLMPipeline) ValidateScheme(s Scheme) error {
	if strings.TrimSpace(s.Name) == "" || len([]rune(s.Name)) > 50 || len([]rune(s.Description)) > 300 ||
		s.EffectiveMediaType() != "image" || strings.TrimSpace(s.Prompt) == "" || len(s.Prompt) > 8000 {
		return ErrInvalid
	}
	if s.OutputMode != "" && s.OutputMode != "text" {
		return ErrInvalid
	}
	if s.Limits.MaxFileBytes < 1 || s.Limits.MaxFileBytes > MaxImageFileBytes ||
		s.Limits.MaxBatchFiles < 1 || s.Limits.MaxBatchFiles > MaxImageBatchFiles ||
		s.Limits.MaxBatchBytes < s.Limits.MaxFileBytes || s.Limits.MaxBatchBytes > MaxBatchMediaBytes ||
		s.Limits.MaxAudioSeconds != 0 || s.Limits.FormatLimits != nil {
		return ErrInvalid
	}
	if err := validateVisionScheme(s); err != nil {
		return err
	}
	return validateRetention(s.Retention)
}

func (imageBatchLLMPipeline) NextStage(v Snapshot, i int) string {
	if v.Cancelled || v.Task.Status == "cancelled" || v.Task.Status == "unknown" {
		return ""
	}
	x := v.Task.Results[i]
	if x.Vision != nil && x.Vision.Status == "queued" {
		return StageVision
	}
	return ""
}

func (imageBatchLLMPipeline) Execute(ctx context.Context, w Work, deps StageDeps) Completion {
	done := Completion{Work: w}
	done.Usage.Model = w.Scheme.Model
	fail := func(reason, msg string, unknown bool) Completion {
		done.Failed, done.Unknown, done.FailReason, done.FailMessage = true, unknown, reason, msg
		return done
	}
	if w.Stage != StageVision || w.Scheme.Vision == nil {
		return fail("", "识图阶段无效", false)
	}
	if deps.Vision == nil {
		return fail("", "识图模型客户端未初始化", false)
	}
	if deps.Storage == nil || !deps.Storage.Enabled() {
		return fail("", ErrStorageDisabled.Error(), false)
	}
	var sources []MediaRecord
	for _, m := range w.Media {
		if m.Role == MediaRoleSource && m.ObjectKey != "" && m.PurgedAt == nil {
			sources = append(sources, m)
		}
	}
	sort.SliceStable(sources, func(i, j int) bool { return sources[i].Seq < sources[j].Seq })
	if len(sources) == 0 {
		return fail("media_missing", "原始图片已被清理或缺失", false)
	}
	spec := *w.Scheme.Vision
	req := VisionRequest{
		Model:           w.Scheme.Model,
		Prompt:          w.Scheme.Prompt,
		Question:        w.Question,
		Trigger:         w.Trigger,
		Context:         w.Context,
		Output:          spec.OutputSchema,
		MaxOutputTokens: spec.maxTokens(),
	}
	for _, m := range sources {
		signed, _, err := deps.Storage.PresignGet(ctx, m.ObjectKey, spec.urlTTL(), "")
		if err != nil {
			return fail("", "生成图片访问链接失败", false)
		}
		req.Images = append(req.Images, VisionImageInput{Seq: m.Seq, MimeType: m.MimeType, Width: m.Width, Height: m.Height, URL: signed})
	}

	callCtx, cancel := context.WithTimeout(ctx, visionChatTimeout)
	raw, usage, err := deps.Vision.AnalyzeImages(callCtx, deps.Config, req)
	cancel()
	done.Usage = usage
	done.Usage.Model = w.Scheme.Model
	switch {
	case errors.Is(err, ErrRateLimited) && w.Attempts < 3:
		next := deps.Now().UTC().Add(time.Duration(1<<max(0, w.Attempts)) * time.Second)
		done.Requeue = true
		done.NextAt = &next
		return done
	case errors.Is(err, ErrProviderRejected) || errors.Is(err, ErrRateLimited):
		return fail("provider_rejected", "识图模型拒绝或限流，请稍后重试", false)
	case errors.Is(err, ErrInvalid):
		slog.WarnContext(ctx, "recognition vision response unusable", "task_key", w.TaskKey, "model", w.Scheme.Model, "reason", err.Error())
		return fail("invalid_format", "识图模型输出不完整或无法解析", false)
	case err != nil:
		return fail("submission_uncertain", "识图调用状态待确认，不会自动重复调用", true)
	}

	out, perr := ParseVisionOutput(spec.OutputSchema, raw, spec.criticalMin())
	if perr == nil {
		done.Result, done.AlarmDowngraded = &out.Result, out.Downgraded
		return done
	}
	slog.WarnContext(ctx, "recognition vision output invalid", "task_key", w.TaskKey, "model", w.Scheme.Model, "raw_bytes", len(raw), "reason", perr.Error())

	// Exactly one text-only correction attempt; images are never re-sent.
	repairReq := req
	repairReq.Images = nil
	repairCtx, repairCancel := context.WithTimeout(ctx, visionRepairTimeout)
	fixed, repairUsage, rerr := deps.Vision.RepairVisionOutput(repairCtx, deps.Config, repairReq, raw, perr.Error())
	repairCancel()
	repairUsage.Model = w.Scheme.Model
	done.RepairUsage = &repairUsage
	if rerr == nil {
		if out, perr = ParseVisionOutput(spec.OutputSchema, fixed, spec.criticalMin()); perr == nil {
			done.Result, done.AlarmDowngraded, done.Repaired = &out.Result, out.Downgraded, true
			return done
		}
		slog.WarnContext(ctx, "recognition vision output still invalid after repair", "task_key", w.TaskKey, "reason", perr.Error())
		raw = fixed
	}
	if spec.FallbackOnInvalid {
		if text := fallbackText(raw); text != "" {
			done.Failed, done.FailReason, done.FailMessage = true, "schema_fallback", "识图输出格式不符合方案要求，已保留文本结果"
			done.FallbackText = text
			return done
		}
	}
	return fail("invalid_format", "识图输出格式不符合方案要求", false)
}

// fallbackText keeps readable model text when structured parsing failed.
func fallbackText(raw []byte) string {
	text := strings.TrimSpace(string(stripJSONCodeFence(raw)))
	text = stripControl(text)
	return clipRunes(text, 4000)
}

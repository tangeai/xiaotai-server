package recognition

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type Snapshot struct {
	// Cancelled records whole-task cancellation independently of partial output.
	Cancelled bool      `json:"cancelled,omitempty"`
	Task      Task      `json:"task"`
	Schemes   []Scheme  `json:"schemes"`
	Internal  []*Result `json:"internal"`
	// Context is the trusted server-side information injected into image prompts.
	Context *ImageContext `json:"context,omitempty"`
}

// PublicTask projects legacy and unified snapshots without changing persisted
// data or consulting the current type catalogue. HTTP and outbox use this projection.
func (v Snapshot) PublicTask() Task {
	v.Task.Results = append([]Item(nil), v.Task.Results...)
	if v.Cancelled || v.Task.Status == "cancelled" {
		v.Cancelled = true
		for i := range v.Task.Results {
			v.cancelItem(i)
		}
	}
	v.Aggregate()
	for i := range v.Task.Results {
		x := &v.Task.Results[i]
		if x.Name == "" {
			for _, scheme := range v.Schemes {
				if scheme.ID == x.SchemeID && scheme.Version == x.SchemeVersion {
					x.Name = scheme.Name
					break
				}
			}
		}
		if x.OutputMode == "audio" {
			x.Result = nil
		}
	}
	return v.Task
}

func (x Item) effectivePipeline() string {
	if x.Pipeline != "" {
		return x.Pipeline
	}
	if x.ASR != nil {
		return PipelineAudioASRLLM
	}
	return PipelineAudioDirect
}

func (x Item) deliverable() bool {
	if x.effectivePipeline() == PipelineImageBatchLLM {
		return x.Result != nil
	}
	if x.effectivePipeline() == PipelineAudioASRLLM {
		return x.ASR != nil && x.ASR.Status == "succeeded"
	}
	return (x.OutputMode != "audio" && x.Result != nil) || x.Speech.Status == "ready"
}

func (x Item) overallStatus() string {
	if x.effectivePipeline() == PipelineImageBatchLLM {
		return x.visionOverallStatus()
	}
	if x.effectivePipeline() == PipelineAudioASRLLM {
		return x.asrOverallStatus()
	}
	if x.Status == "unknown" || x.Speech.Status == "unknown" {
		return "unknown"
	}
	if x.Status == "cancelled" || (x.Speech.Status == "skipped" && x.Speech.Error != nil && x.Speech.Error.Code == 40901) {
		if x.deliverable() {
			return "partial_failed"
		}
		return "cancelled"
	}
	if x.Status != "succeeded" {
		return x.Status
	}
	if x.OutputMode == "text" || x.Speech.Status == "ready" {
		return "succeeded"
	}
	switch x.Speech.Status {
	case "pending", "synthesizing":
		return "processing"
	default:
		if x.deliverable() {
			return "partial_failed"
		}
		return "failed"
	}
}

func (x Item) visionOverallStatus() string {
	switch {
	case x.Status == "unknown" || (x.Vision != nil && x.Vision.Status == "unknown"):
		return "unknown"
	case x.Status == "cancelled":
		if x.deliverable() {
			return "partial_failed"
		}
		return "cancelled"
	case x.Vision != nil && x.Vision.Status == "fallback":
		return "partial_failed"
	}
	return x.Status
}

func (x Item) asrOverallStatus() string {
	if x.ASR == nil {
		return x.Status
	}
	if x.ASR.Status == "unknown" || (x.SummaryStage != nil && x.SummaryStage.Status == "unknown") {
		return "unknown"
	}
	if x.Status == "cancelled" || x.ASR.Status == "cancelled" {
		if x.deliverable() {
			return "partial_failed"
		}
		return "cancelled"
	}
	switch x.ASR.Status {
	case "queued":
		return "queued"
	case "submitting", "polling", "processing":
		return "processing"
	case "failed":
		return "failed"
	case "succeeded":
		if x.SummaryStage == nil || x.SummaryStage.Status == "skipped" || x.SummaryStage.Status == "succeeded" {
			return "succeeded"
		}
		switch x.SummaryStage.Status {
		case "queued", "processing":
			return "processing"
		case "failed", "cancelled":
			return "partial_failed"
		default:
			return "unknown"
		}
	default:
		return "unknown"
	}
}

func (v *Snapshot) Aggregate() {
	good, bad, cancelled := 0, 0, 0
	started, pending, unknown := v.Task.Status == "processing", false, false
	wholeCancelled := v.Cancelled || v.Task.Status == "cancelled"
	for i := range v.Task.Results {
		x := &v.Task.Results[i]
		x.OverallStatus = x.overallStatus()
		if x.deliverable() {
			good++
		}
		if x.Status == "processing" || x.Status == "succeeded" || x.Status == "failed" ||
			(x.ASR != nil && x.ASR.Status != "queued") {
			started = true
		}
		switch x.OverallStatus {
		case "unknown":
			unknown = true
		case "queued", "processing":
			pending = true
		case "failed", "partial_failed":
			bad++
		case "cancelled":
			cancelled++
		}
	}
	switch {
	case wholeCancelled:
		v.Task.Status = "cancelled"
		if good > 0 {
			v.Task.Status = "partial_failed"
		}
	case unknown:
		v.Task.Status = "unknown"
	case pending:
		v.Task.Status = "queued"
		if started {
			v.Task.Status = "processing"
		}
	case bad == 0 && cancelled == 0:
		v.Task.Status = "succeeded"
	case good > 0:
		v.Task.Status = "partial_failed"
	case bad > 0:
		v.Task.Status = "failed"
	default:
		v.Task.Status = "cancelled"
	}
}

// ValidatePolicy checks a submission against the locked device policy.
func ValidatePolicy(p Policy, revision int64) error {
	if !p.Enabled || !p.Allowed {
		return ErrDisabled
	}
	if p.Revision != revision {
		return ErrConflict
	}
	return nil
}

// NewSnapshot validates the locked policy/quota snapshot and fixes the execution order
// for audio_direct requests.
func NewSnapshot(device string, req Request, p Policy, schemes []Scheme, usage Usage, now time.Time) (Snapshot, error) {
	if err := ValidatePolicy(p, req.Revision); err != nil {
		return Snapshot{}, err
	}
	if len(schemes) == 0 {
		return Snapshot{}, ErrDisabled
	}
	for _, scheme := range schemes {
		if !scheme.Enabled {
			return Snapshot{}, ErrConflict
		}
		if !ValidAudio(req.Data, scheme.Limits) {
			return Snapshot{}, ErrInvalid
		}
	}
	if usage.Used+int64(len(schemes)) > p.MonthlyLimit {
		return Snapshot{}, ErrQuota
	}
	primaryScheme := schemes[0].ID
	v := Snapshot{
		Task: Task{
			ID:              req.ID,
			DeviceID:        device,
			Pipeline:        PipelineAudioDirect,
			PrimarySchemeID: primaryScheme,
			MediaType:       "audio",
			MediaCount:      1,
			FileBytes:       int64(len(req.Data)),
			DurationMS:      WAVDurationMS(req.Data),
			Status:          "queued",
			Revision:        1,
			Results:         []Item{},
			CreatedAt:       now,
		},
		Schemes:  append([]Scheme(nil), schemes...),
		Internal: make([]*Result, len(schemes)),
	}
	for i, x := range schemes {
		speech := "pending"
		if x.OutputMode == "text" {
			speech = "skipped"
		}
		v.Task.Results = append(v.Task.Results, Item{
			Name:          x.Name,
			OverallStatus: "queued",
			ID:            fmt.Sprintf("item_%d", i+1),
			Order:         i + 1,
			SchemeID:      x.ID,
			SchemeVersion: x.Version,
			Pipeline:      PipelineAudioDirect,
			OutputMode:    x.OutputMode,
			Status:        "queued",
			Speech:        Speech{Status: speech},
		})
	}
	return v, nil
}

// NewASRSnapshot validates the locked policy, monthly count & audio-second quotas,
// and builds an initial Snapshot for one audio_asr_llm meeting-notes submission.
func NewASRSnapshot(device, publicID string, req LongUploadRequest, p Policy, scheme Scheme, usage Usage, durationMS int64, now time.Time) (Snapshot, error) {
	if err := ValidatePolicy(p, req.Revision); err != nil {
		return Snapshot{}, err
	}
	scheme = scheme.Normalize()
	if !scheme.Enabled || scheme.EffectivePipeline() != PipelineAudioASRLLM {
		return Snapshot{}, ErrConflict
	}
	if usage.Used+1 > p.MonthlyLimit {
		return Snapshot{}, ErrQuota
	}
	addSeconds := (durationMS + 999) / 1000
	if addSeconds < 1 {
		addSeconds = 1
	}
	if usage.AudioSeconds+addSeconds > p.MonthlyAudioSeconds {
		return Snapshot{}, ErrQuota
	}
	diarization := true
	if scheme.ASR != nil {
		diarization = scheme.ASR.DiarizationEnabled
	}
	var summaryStage *SummaryStage
	if scheme.Summary != nil && scheme.Summary.Enabled {
		schema := scheme.Summary.OutputSchema
		summaryStage = &SummaryStage{
			Status:       "queued",
			OutputSchema: &schema,
		}
	} else {
		summaryStage = &SummaryStage{Status: "skipped"}
	}
	ret := scheme.EffectiveRetention()
	var resultExpires *time.Time
	if ret.ResultDays > 0 {
		t := now.Add(time.Duration(ret.ResultDays) * 24 * time.Hour)
		resultExpires = &t
	}
	v := Snapshot{
		Task: Task{
			PublicID:        publicID,
			ID:              req.ID,
			DeviceID:        device,
			Pipeline:        PipelineAudioASRLLM,
			PrimarySchemeID: scheme.ID,
			MediaType:       "audio",
			MediaCount:      1,
			FileBytes:       req.FileBytes,
			DurationMS:      durationMS,
			ResultExpiresAt: resultExpires,
			Status:          "queued",
			Revision:        1,
			Results: []Item{{
				Name:          scheme.Name,
				OverallStatus: "queued",
				ID:            "item_1",
				Order:         1,
				SchemeID:      scheme.ID,
				SchemeVersion: scheme.Version,
				Pipeline:      PipelineAudioASRLLM,
				OutputMode:    "text",
				Status:        "queued",
				ASR: &ASRStage{
					Status:      "queued",
					Diarization: diarization,
				},
				SummaryStage: summaryStage,
				Speech:       Speech{Status: "skipped"},
			}},
			CreatedAt: now,
		},
		Schemes:  []Scheme{scheme},
		Internal: make([]*Result, 1),
	}
	return v, nil
}

// ImageSnapshotRequest carries the validated upload facts needed to freeze a task.
type ImageSnapshotRequest struct {
	ID       string
	Revision int64
	Question string
	Trigger  string
	Uploads  []ImageUpload
	Context  ImageContext
}

// CheckImageLimits enforces scheme limits against the raw uploads: count,
// per-file and per-batch bytes, and accepted containers.
func CheckImageLimits(scheme Scheme, uploads []ImageUpload) error {
	if scheme.Vision == nil {
		return ErrInvalid
	}
	if len(uploads) < 1 || len(uploads) > scheme.Limits.MaxBatchFiles {
		return ErrInvalid
	}
	var total int64
	for _, u := range uploads {
		if u.RawBytes > scheme.Limits.MaxFileBytes {
			return ErrTooLarge
		}
		total += u.RawBytes
		if !scheme.Vision.AllowsContainer(u.RawContainer) {
			return ErrUnsupportedMedia
		}
	}
	if total > scheme.Limits.MaxBatchBytes {
		return ErrTooLarge
	}
	return nil
}

// NewImageSnapshot validates the locked policy, scheme limits and both monthly
// quotas (request count and image count), then freezes scheme, scheme version
// and schema version into a queued image_batch_llm task.
func NewImageSnapshot(device, publicID string, req ImageSnapshotRequest, p Policy, scheme Scheme, usage Usage, now time.Time) (Snapshot, error) {
	if err := ValidatePolicy(p, req.Revision); err != nil {
		return Snapshot{}, err
	}
	scheme = scheme.Normalize()
	if !scheme.Enabled || scheme.EffectivePipeline() != PipelineImageBatchLLM || scheme.Vision == nil {
		return Snapshot{}, ErrConflict
	}
	if err := CheckImageLimits(scheme, req.Uploads); err != nil {
		return Snapshot{}, err
	}
	if usage.Used+1 > p.MonthlyLimit || usage.ImageCount+int64(len(req.Uploads)) > p.MonthlyImageLimit {
		return Snapshot{}, ErrQuota
	}
	var fileBytes int64
	for _, u := range req.Uploads {
		fileBytes += u.Bytes
	}
	schema := scheme.Vision.OutputSchema
	ret := scheme.EffectiveRetention()
	var resultExpires *time.Time
	if ret.ResultDays > 0 {
		t := now.Add(time.Duration(ret.ResultDays) * 24 * time.Hour)
		resultExpires = &t
	}
	ctxCopy := req.Context
	return Snapshot{
		Task: Task{
			PublicID:        publicID,
			ID:              req.ID,
			DeviceID:        device,
			Pipeline:        PipelineImageBatchLLM,
			PrimarySchemeID: scheme.ID,
			MediaType:       "image",
			MediaCount:      len(req.Uploads),
			FileBytes:       fileBytes,
			ResultExpiresAt: resultExpires,
			Question:        req.Question,
			Trigger:         req.Trigger,
			Status:          "queued",
			Revision:        1,
			Results: []Item{{
				Name:          scheme.Name,
				OverallStatus: "queued",
				ID:            "item_1",
				Order:         1,
				SchemeID:      scheme.ID,
				SchemeVersion: scheme.Version,
				SchemaVersion: scheme.Vision.SchemaVersion,
				Pipeline:      PipelineImageBatchLLM,
				OutputMode:    "text",
				Status:        "queued",
				Vision: &VisionStage{
					Status:        "queued",
					BatchMode:     scheme.Vision.BatchMode,
					SchemaVersion: scheme.Vision.SchemaVersion,
					OutputSchema:  &schema,
				},
				Speech: Speech{Status: "skipped"},
			}},
			CreatedAt: now,
		},
		Schemes:  []Scheme{scheme},
		Internal: make([]*Result, 1),
		Context:  &ctxCopy,
	}, nil
}

// Complete advances one leased stage; SQL lease checks fence late completions before calling it.
func (v *Snapshot) Complete(done Completion) string {
	x := &v.Task.Results[done.Work.ItemIndex]
	status := "succeeded"
	if done.Failed {
		status = "failed"
	}
	if done.Unknown {
		status = "unknown"
	}
	msg := done.FailMessage
	if msg == "" {
		msg = "模型调用未完成，请查询任务状态"
	}
	failure := &Failure{Code: 50200, Message: msg}

	switch done.Work.Stage {
	case "analysis":
		x.Status = status
		if done.Failed {
			x.Error = failure
			x.Speech.Status = "skipped"
		} else {
			x.Result = done.Result
			v.Internal[done.Work.ItemIndex] = done.Result
		}
	case "tts":
		if done.Failed {
			x.Speech.Status = status
			x.Speech.Error = failure
		} else {
			x.Speech = Speech{Status: "ready", Format: "wav", URL: fmt.Sprintf("/v1/recognition/requests/%s/audio/%s", v.Task.ID, x.ID)}
		}
	case "asr_submit":
		if x.ASR == nil {
			x.ASR = &ASRStage{}
		}
		if done.Failed {
			x.ASR.Status = status
			x.ASR.Error = failure
			x.Status = status
			x.Error = failure
			if x.SummaryStage != nil && x.SummaryStage.Status == "queued" {
				x.SummaryStage.Status = "skipped"
			}
		} else {
			x.ASR.Status = "polling"
			x.Status = "processing"
			status = "processing"
		}
	case "asr_poll":
		if x.ASR == nil {
			x.ASR = &ASRStage{}
		}
		if done.Requeue {
			x.ASR.Status = "polling"
			x.Status = "processing"
			status = "processing"
		} else if done.Failed {
			x.ASR.Status = status
			x.ASR.Error = failure
			x.Status = status
			x.Error = failure
			if x.SummaryStage != nil && x.SummaryStage.Status == "queued" {
				x.SummaryStage.Status = "skipped"
			}
		} else {
			x.ASR.Status = "succeeded"
			x.ASR.SegmentCount = len(done.Segments)
			if x.SummaryStage == nil || x.SummaryStage.Status == "skipped" {
				x.Status = "succeeded"
				x.Result = &Result{
					Summary: fmt.Sprintf("已完成转写（共 %d 句）", len(done.Segments)),
					Labels:  []string{},
					Details: map[string]any{},
				}
			} else {
				x.Status = "processing"
			}
		}
	case "summary":
		if x.SummaryStage == nil {
			x.SummaryStage = &SummaryStage{}
		}
		if done.Requeue {
			x.SummaryStage.Status = "queued"
			x.Status = "processing"
			status = "processing"
		} else if done.Failed {
			x.SummaryStage.Status = status
			x.SummaryStage.Reason = done.FailReason
			x.SummaryStage.Error = failure
			if done.Unknown {
				x.Status = "unknown"
			} else {
				x.Status = "succeeded" // ASR succeeded; overallStatus becomes partial_failed.
			}
		} else {
			x.SummaryStage.Status = "succeeded"
			x.SummaryStage.StructuredResult = done.StructuredResult
			x.Status = "succeeded"
			x.Result = done.Result
			v.Internal[done.Work.ItemIndex] = done.Result
		}
	case StageVision:
		v.completeVision(x, done, failure, &status)
	}
	v.Aggregate()
	return status
}

const fallbackUnverifiedSpeechText = "识图结果格式异常，安全情况未判定，请在应用内查看详情"

// completeVision records the outcome of the single multimodal call.
func (v *Snapshot) completeVision(x *Item, done Completion, failure *Failure, status *string) {
	if x.Vision == nil {
		x.Vision = &VisionStage{}
	}
	switch {
	case done.Requeue:
		x.Vision.Status = "queued"
		x.Status = "processing"
		*status = "processing"
	case done.Failed && done.Unknown:
		x.Vision.Status, x.Vision.Reason, x.Vision.Error = "unknown", done.FailReason, failure
		x.Status, x.Error = "unknown", failure
		x.Speech.Status = "skipped"
	case done.Failed && done.FallbackText != "":
		// Schema violation after the correction attempt: keep the text, mark partial.
		// Never swallow potential hazards into alarm.level=none, and never let the
		// device speak unvalidated raw model output (which could be partial JSON
		// claiming "no anomaly" while safety status is actually unverified).
		x.Vision.Status, x.Vision.Reason, x.Vision.Error = "fallback", done.FailReason, failure
		x.Vision.FallbackText = done.FallbackText
		x.Status = "succeeded"
		*status = "succeeded"
		summary := clipRunes(collapseSpaces(stripControl(done.FallbackText)), 200)
		speech := sanitizeSpeechText(fallbackUnverifiedSpeechText)
		x.Result = &Result{
			Summary:    summary,
			SpeechText: speech,
			AlarmInfo: &Alarm{
				Level:  AlarmLevelInfo,
				Type:   "unverified",
				Reason: "模型输出未通过格式校验，安全警告未判定，请查看保留原文",
			},
			Labels:  []string{},
			Details: map[string]any{},
		}
		v.Internal[done.Work.ItemIndex] = x.Result
	case done.Failed:
		x.Vision.Status, x.Vision.Reason, x.Vision.Error = "failed", done.FailReason, failure
		x.Status, x.Error = "failed", failure
		x.Speech.Status = "skipped"
	default:
		x.Vision.Status = "succeeded"
		x.Vision.Repaired = done.Repaired
		x.Vision.AlarmDowngraded = done.AlarmDowngraded
		x.Status = "succeeded"
		x.Result = done.Result
		v.Internal[done.Work.ItemIndex] = done.Result
	}
}

// AlarmNotification returns the display text from the first successful abnormal analysis.
func (v Snapshot) AlarmNotification(index int, stage string) (string, bool) {
	if stage != "analysis" || index < 0 || index >= len(v.Task.Results) || index >= len(v.Internal) || v.Task.Results[index].Status != "succeeded" {
		return "", false
	}
	result := v.Internal[index]
	if result == nil || !result.Alarm {
		return "", false
	}
	var labels []string
	for _, label := range result.Labels {
		text := strings.Join(strings.Fields(label), " ")
		if text != "" && !slices.Contains(labels, text) {
			labels = append(labels, text)
		}
	}
	display := []rune(strings.Join(labels, "、"))
	return string(display[:min(len(display), 256)]), true
}

func (v *Snapshot) Cancel() {
	v.Cancelled = true
	for i := range v.Task.Results {
		v.cancelItem(i)
	}
	v.Aggregate()
}

func (v *Snapshot) cancelItem(i int) {
	x := &v.Task.Results[i]
	failure := &Failure{Code: 40901, Message: "识别处理已取消"}
	if x.Status == "queued" || x.Status == "processing" {
		x.Status = "cancelled"
		x.Error = failure
	}
	if x.Speech.Status == "pending" || x.Speech.Status == "synthesizing" {
		x.Speech.Status = "skipped"
		x.Speech.Error = failure
	}
	if x.ASR != nil && (x.ASR.Status == "queued" || x.ASR.Status == "submitting" || x.ASR.Status == "polling" || x.ASR.Status == "processing") {
		x.ASR.Status = "cancelled"
		x.ASR.Error = failure
	}
	if x.SummaryStage != nil && (x.SummaryStage.Status == "queued" || x.SummaryStage.Status == "processing") {
		x.SummaryStage.Status = "cancelled"
		x.SummaryStage.Error = failure
	}
	if x.Vision != nil && (x.Vision.Status == "queued" || x.Vision.Status == "processing") {
		x.Vision.Status = "cancelled"
		x.Vision.Error = failure
	}
}

func (v *Snapshot) DisableItem(i int) {
	v.cancelItem(i)
	v.Aggregate()
}

func (v *Snapshot) Start(i int, stage string) {
	x := &v.Task.Results[i]
	switch stage {
	case "analysis":
		x.Status = "processing"
	case "tts":
		x.Speech.Status = "synthesizing"
	case "asr_submit":
		if x.ASR != nil {
			x.ASR.Status = "submitting"
		}
		x.Status = "processing"
	case "asr_poll":
		if x.ASR != nil {
			x.ASR.Status = "polling"
		}
		x.Status = "processing"
	case "summary":
		if x.SummaryStage != nil {
			x.SummaryStage.Status = "processing"
		}
		x.Status = "processing"
	case StageVision:
		if x.Vision != nil {
			x.Vision.Status = "processing"
		}
		x.Status = "processing"
	}
	v.Task.Status = "processing"
	v.Task.Revision++
}

func (v *Snapshot) Expire() {
	v.Task.Status = "unknown"
	for i := range v.Task.Results {
		x := &v.Task.Results[i]
		if x.effectivePipeline() == PipelineAudioASRLLM {
			if x.ASR != nil && (x.ASR.Status == "submitting" || x.ASR.Status == "polling" || x.ASR.Status == "processing") {
				x.ASR.Status = "unknown"
				x.ASR.Error = &Failure{Code: 50200, Message: "语音转写结果待确认，不会自动重复提交"}
				x.Status = "unknown"
			}
			if x.SummaryStage != nil && x.SummaryStage.Status == "processing" {
				x.SummaryStage.Status = "unknown"
				x.SummaryStage.Error = &Failure{Code: 50200, Message: "会议纪要生成结果待确认，不会自动重复调用"}
			}
			x.OverallStatus = x.overallStatus()
			continue
		}
		if x.effectivePipeline() == PipelineImageBatchLLM {
			if x.Status == "processing" {
				failure := &Failure{Code: 50200, Message: "识图结果待确认，不会自动重复调用"}
				x.Status, x.Error = "unknown", failure
				if x.Vision != nil {
					x.Vision.Status, x.Vision.Error = "unknown", failure
				}
			}
			x.OverallStatus = x.overallStatus()
			continue
		}
		if x.Status == "processing" {
			x.Status = "unknown"
			x.Error = &Failure{Code: 50200, Message: "调用结果待确认，不会自动重复调用"}
			x.Speech.Status = "skipped"
		}
		if x.Speech.Status == "synthesizing" {
			x.Speech.Status = "unknown"
			x.Speech.Error = &Failure{Code: 50200, Message: "语音合成结果待确认"}
		}
	}
}

// NextStage delegates to the item's registered Pipeline to preserve stage order.
func (v Snapshot) NextStage(i int) string {
	if i < 0 || i >= len(v.Task.Results) {
		return ""
	}
	p, ok := PipelineFor(v.Task.Results[i].effectivePipeline())
	if !ok {
		return ""
	}
	return p.NextStage(v, i)
}

// IsTerminalStatus reports whether status is a completed/non-running task status.
func IsTerminalStatus(status string) bool {
	switch status {
	case "succeeded", "partial_failed", "failed", "unknown", "cancelled", "discarded":
		return true
	default:
		return false
	}
}

// Reprocess resets a completed/terminal task to run again using the latest
// scheme definitions (prompts, models, and FormatSpec) without consuming new
// monthly quota. For audio_asr_llm tasks with an existing transcript, ASR is
// reused and only the summary stage is re-queued; otherwise source audio is
// required to rerun from the beginning.
func (v *Snapshot) Reprocess(latestSchemes map[string]Scheme, hasSourceMedia, hasTranscript bool) error {
	if !IsTerminalStatus(v.Task.Status) || v.Task.Status == "discarded" {
		return ErrConflict
	}
	if len(v.Task.Results) == 0 || len(v.Schemes) != len(v.Task.Results) {
		return ErrInvalid
	}
	pipeline := v.Task.Pipeline
	if pipeline == "" {
		pipeline = v.Schemes[0].EffectivePipeline()
	}

	switch pipeline {
	case PipelineAudioASRLLM:
		x := &v.Task.Results[0]
		sc, ok := latestSchemes[x.SchemeID]
		if !ok {
			return ErrNotFound
		}
		sc = sc.Normalize()
		if !sc.Enabled || sc.EffectivePipeline() != PipelineAudioASRLLM {
			return ErrConflict
		}
		v.Schemes[0] = sc
		if len(v.Internal) != len(v.Task.Results) {
			v.Internal = make([]*Result, len(v.Task.Results))
		}
		v.Internal[0] = nil
		v.Cancelled = false
		x.Name = sc.Name
		x.SchemeVersion = sc.Version
		x.Result = nil
		x.Error = nil

		if hasTranscript {
			if sc.Summary == nil || !sc.Summary.Enabled {
				return ErrConflict
			}
			schema := sc.Summary.OutputSchema
			if x.ASR == nil {
				x.ASR = &ASRStage{}
			}
			x.ASR.Status = "succeeded"
			x.ASR.Error = nil
			x.SummaryStage = &SummaryStage{
				Status:       "queued",
				OutputSchema: &schema,
			}
			x.Status = "processing"
		} else {
			if !hasSourceMedia {
				return ErrMediaUnavailable
			}
			diarization := true
			if sc.ASR != nil {
				diarization = sc.ASR.DiarizationEnabled
			}
			x.ASR = &ASRStage{
				Status:      "queued",
				Diarization: diarization,
			}
			if sc.Summary != nil && sc.Summary.Enabled {
				schema := sc.Summary.OutputSchema
				x.SummaryStage = &SummaryStage{
					Status:       "queued",
					OutputSchema: &schema,
				}
			} else {
				x.SummaryStage = &SummaryStage{Status: "skipped"}
			}
			x.Status = "queued"
		}

	case PipelineAudioDirect:
		if !hasSourceMedia {
			return ErrMediaUnavailable
		}
		if len(v.Internal) != len(v.Task.Results) {
			v.Internal = make([]*Result, len(v.Task.Results))
		}
		updated := make([]Scheme, len(v.Schemes))
		for i := range v.Task.Results {
			sc, ok := latestSchemes[v.Task.Results[i].SchemeID]
			if !ok {
				return ErrNotFound
			}
			sc = sc.Normalize()
			if !sc.Enabled || sc.EffectivePipeline() != PipelineAudioDirect {
				return ErrConflict
			}
			updated[i] = sc
		}
		v.Cancelled = false
		for i := range v.Task.Results {
			sc := updated[i]
			v.Schemes[i] = sc
			v.Internal[i] = nil
			x := &v.Task.Results[i]
			x.Name = sc.Name
			x.SchemeVersion = sc.Version
			x.OutputMode = sc.OutputMode
			x.Status = "queued"
			x.Result = nil
			x.Error = nil
			if sc.OutputMode == "text" {
				x.Speech = Speech{Status: "skipped"}
			} else {
				x.Speech = Speech{Status: "pending"}
			}
		}

	default:
		return ErrUnsupportedMedia
	}

	v.Task.Revision++
	v.Aggregate()
	return nil
}

package recognitionprovider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"thing-connect/internal/objstore"
	r "thing-connect/internal/recognition"
)

type visionEvalManifest struct {
	Description           string           `json:"description,omitempty"`
	DefaultScheme         string           `json:"default_scheme,omitempty"`
	PromptOverride        string           `json:"prompt_override,omitempty"`
	CriticalMinConfidence *float64         `json:"critical_min_confidence,omitempty"`
	FallbackOnInvalid     *bool            `json:"fallback_on_invalid,omitempty"`
	Cases                 []visionEvalCase `json:"cases"`
}

type visionEvalCase struct {
	ID             string   `json:"id"`
	Category       string   `json:"category"`
	Scheme         string   `json:"scheme,omitempty"`
	PromptOverride string   `json:"prompt_override,omitempty"`
	Trigger        string   `json:"trigger,omitempty"`
	Question       string   `json:"question,omitempty"`
	DeviceName     string   `json:"device_name,omitempty"`
	DeviceModel    string   `json:"device_model,omitempty"`
	Files          []string `json:"files,omitempty"`
	URLs           []string `json:"urls,omitempty"`
	ExpectAlarm    bool     `json:"expect_alarm"`
	ExpectedLevels []string `json:"expected_levels,omitempty"`
	ExpectedTypes  []string `json:"expected_types,omitempty"`
	Note           string   `json:"note,omitempty"`
}

type visionEvalRow struct {
	ID              string
	Category        string
	Files           string
	Scheme          string
	Status          string
	AlarmLevel      string
	AlarmType       string
	Confidence      float64
	Repaired        bool
	AlarmDowngraded bool
	Expected        string
	Verdict         string // PASS, FP, FN, MISMATCH, ERROR
	Summary         string
	SpeechText      string
	LatencyMS       int64
	TotalTokens     int64
	Error           string
}

type visionEvalSummary struct {
	Model          string
	BaseURL        string
	CriticalMin    float64
	Transport      string
	Concurrency    int
	GeneratedAtUTC string
	Total          int
	Passed         int
	FalsePositives int
	FalseNegatives int
	Mismatches     int
	Errors         int
	Repaired       int
	Downgraded     int
	TotalTokens    int64
	AvgLatencyMS   int64
}

func resolveEvalScheme(name string, manifest visionEvalManifest, cas visionEvalCase, modelOverride string, criticalOverride *float64) r.Scheme {
	chosen := strings.TrimSpace(cas.Scheme)
	if chosen == "" {
		chosen = strings.TrimSpace(manifest.DefaultScheme)
	}
	presets := r.DefaultImageSchemes()
	scheme := presets[0]
	switch strings.ToLower(chosen) {
	case "", "general", r.ImageSchemeGeneralID:
		scheme = presets[0]
	case "wiki", r.ImageSchemeWikiID:
		scheme = presets[1]
	case "scene", r.ImageSchemeSceneID:
		scheme = presets[2]
	default:
		for _, p := range presets {
			if p.ID == chosen || p.Name == chosen {
				scheme = p
				break
			}
		}
	}
	scheme = scheme.Normalize()
	if strings.TrimSpace(manifest.PromptOverride) != "" {
		scheme.Prompt = strings.TrimSpace(manifest.PromptOverride)
	}
	if strings.TrimSpace(cas.PromptOverride) != "" {
		scheme.Prompt = strings.TrimSpace(cas.PromptOverride)
	}
	if strings.TrimSpace(modelOverride) != "" {
		scheme.Model = strings.TrimSpace(modelOverride)
	}
	if manifest.CriticalMinConfidence != nil {
		v := *manifest.CriticalMinConfidence
		scheme.Vision.CriticalMinConfidence = &v
	}
	if criticalOverride != nil {
		v := *criticalOverride
		scheme.Vision.CriticalMinConfidence = &v
	}
	if manifest.FallbackOnInvalid != nil {
		scheme.Vision.FallbackOnInvalid = *manifest.FallbackOnInvalid
	}
	if name != "" {
		scheme.Name = name
	}
	return scheme
}

func loadEvalManifest(path string) (visionEvalManifest, string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return visionEvalManifest{}, "", err
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return visionEvalManifest{}, "", fmt.Errorf("read manifest: %w", err)
	}
	var m visionEvalManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return visionEvalManifest{}, "", fmt.Errorf("parse manifest JSON: %w", err)
	}
	if len(m.Cases) == 0 {
		return visionEvalManifest{}, "", errors.New("manifest contains no cases")
	}
	return m, filepath.Dir(absPath), nil
}

func runSingleVisionEvalCase(
	ctx context.Context,
	provider r.VisionProvider,
	storage *objstore.Client,
	cfg r.Config,
	baseDir string,
	manifest visionEvalManifest,
	cas visionEvalCase,
	modelOverride string,
	criticalOverride *float64,
) visionEvalRow {
	start := time.Now()
	scheme := resolveEvalScheme("", manifest, cas, modelOverride, criticalOverride)
	trigger := strings.TrimSpace(cas.Trigger)
	if trigger == "" {
		trigger = r.TriggerManual
	}
	row := visionEvalRow{
		ID:       cas.ID,
		Category: cas.Category,
		Scheme:   scheme.ID,
		Expected: formatExpected(cas),
	}
	if len(cas.Files) > 0 {
		row.Files = strings.Join(cas.Files, ", ")
	} else {
		row.Files = strings.Join(cas.URLs, ", ")
	}

	var (
		imgInputs []r.VisionImageInput
		mediaRecs []r.MediaRecord
		uploaded  []string
	)
	defer func() {
		if storage != nil && storage.Enabled() {
			for _, key := range uploaded {
				delCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = storage.Delete(delCtx, key)
				cancel()
			}
		}
	}()

	if len(cas.Files) > 0 {
		for i, rel := range cas.Files {
			full := rel
			if !filepath.IsAbs(full) {
				full = filepath.Join(baseDir, rel)
			}
			raw, err := os.ReadFile(full)
			if err != nil {
				row.Status = "error"
				row.Verdict = "ERROR"
				row.Error = fmt.Sprintf("read file %s: %v", rel, err)
				row.LatencyMS = time.Since(start).Milliseconds()
				return row
			}
			clean, meta, _, err := r.SanitizeImageBytes(raw)
			if err != nil {
				row.Status = "error"
				row.Verdict = "ERROR"
				row.Error = fmt.Sprintf("sanitize %s: %v", rel, err)
				row.LatencyMS = time.Since(start).Milliseconds()
				return row
			}
			seq := i + 1
			if storage != nil && storage.Enabled() {
				key := fmt.Sprintf("eval-vision/%d/%s/%02d.%s", time.Now().UTC().UnixNano(), sanitizeEvalKey(cas.ID), seq, r.ImageExt(meta.Container))
				if err := storage.Put(ctx, key, bytes.NewReader(clean), int64(len(clean)), meta.MimeType); err != nil {
					row.Status = "error"
					row.Verdict = "ERROR"
					row.Error = fmt.Sprintf("upload eval object %s: %v", rel, err)
					row.LatencyMS = time.Since(start).Milliseconds()
					return row
				}
				uploaded = append(uploaded, key)
				mediaRecs = append(mediaRecs, r.MediaRecord{
					Seq:       seq,
					Role:      r.MediaRoleSource,
					ObjectKey: key,
					MimeType:  meta.MimeType,
					Width:     meta.Width,
					Height:    meta.Height,
					FileBytes: int64(len(clean)),
				})
			} else {
				dataURL := "data:" + meta.MimeType + ";base64," + base64.StdEncoding.EncodeToString(clean)
				imgInputs = append(imgInputs, r.VisionImageInput{
					Seq:      seq,
					MimeType: meta.MimeType,
					Width:    meta.Width,
					Height:   meta.Height,
					URL:      dataURL,
				})
			}
		}
	} else if len(cas.URLs) > 0 {
		for i, u := range cas.URLs {
			imgInputs = append(imgInputs, r.VisionImageInput{Seq: i + 1, URL: strings.TrimSpace(u)})
		}
	} else {
		row.Status = "error"
		row.Verdict = "ERROR"
		row.Error = "case has neither files nor urls"
		row.LatencyMS = time.Since(start).Milliseconds()
		return row
	}

	imgCtx := r.ImageContext{
		ReceivedAt: time.Now().UTC(),
		DeviceName: cas.DeviceName,
		DeviceType: cas.DeviceModel,
	}

	var done r.Completion
	if storage != nil && storage.Enabled() && len(mediaRecs) > 0 {
		// Full production PoolVision pipeline execution (PresignGet -> VisionProvider -> Parse -> Repair -> Fallback).
		p, ok := r.PipelineFor(r.PipelineImageBatchLLM)
		if !ok || r.StagePool(r.StageVision) != r.PoolVision {
			row.Status = "error"
			row.Verdict = "ERROR"
			row.Error = "image_batch_llm pipeline not registered on PoolVision"
			return row
		}
		done = p.Execute(ctx, r.Work{
			Stage:    r.StageVision,
			Scheme:   scheme,
			Question: cas.Question,
			Trigger:  trigger,
			Context:  imgCtx,
			Media:    mediaRecs,
		}, r.StageDeps{
			Config:  cfg,
			Vision:  provider,
			Storage: storage,
			Now:     time.Now,
		})
	} else {
		// Direct VisionProvider execution using identical prompt, shell parsing, 1x repair, and downgrade logic.
		done = executeEvalVisionDirect(ctx, provider, cfg, scheme, cas.Question, trigger, imgCtx, imgInputs)
	}

	row.LatencyMS = time.Since(start).Milliseconds()
	row.Repaired = done.Repaired
	row.AlarmDowngraded = done.AlarmDowngraded
	row.TotalTokens = usageTokens(done.Usage)
	if done.RepairUsage != nil {
		row.TotalTokens += usageTokens(*done.RepairUsage)
	}

	if done.FallbackText != "" {
		row.Status = "partial_failed"
		row.AlarmLevel = r.AlarmLevelInfo
		row.AlarmType = "unverified"
		row.Summary = done.FallbackText
		row.SpeechText = "识图结果格式异常，安全情况未判定，请在应用内查看详情"
		row.Error = done.FailMessage
		row.Verdict = classifyVerdict(cas, row.AlarmLevel, row.AlarmType, false)
		return row
	}
	if done.Failed || done.Result == nil {
		row.Status = "failed"
		row.Verdict = "ERROR"
		row.Error = strings.TrimSpace(done.FailReason + " " + done.FailMessage)
		return row
	}

	row.Status = "succeeded"
	row.Summary = done.Result.Summary
	row.SpeechText = done.Result.SpeechText
	if done.Result.AlarmInfo != nil {
		row.AlarmLevel = done.Result.AlarmInfo.Level
		row.AlarmType = done.Result.AlarmInfo.Type
		row.Confidence = done.Result.AlarmInfo.Confidence
	} else {
		row.AlarmLevel = r.AlarmLevelNone
	}
	row.Verdict = classifyVerdict(cas, row.AlarmLevel, row.AlarmType, true)
	return row
}

func executeEvalVisionDirect(
	ctx context.Context,
	provider r.VisionProvider,
	cfg r.Config,
	scheme r.Scheme,
	question, trigger string,
	imgCtx r.ImageContext,
	imgs []r.VisionImageInput,
) r.Completion {
	var done r.Completion
	spec := *scheme.Vision
	critMin := r.DefaultCriticalMinConfidence
	if spec.CriticalMinConfidence != nil {
		critMin = *spec.CriticalMinConfidence
	}
	maxTok := spec.MaxOutputTokens
	if maxTok <= 0 {
		maxTok = r.DefaultVisionMaxOutputTokens
	}
	req := r.VisionRequest{
		Model:           scheme.Model,
		Prompt:          scheme.Prompt,
		Question:        question,
		Trigger:         trigger,
		Context:         imgCtx,
		Images:          imgs,
		Output:          spec.OutputSchema,
		MaxOutputTokens: maxTok,
	}
	raw, usage, err := provider.AnalyzeImages(ctx, cfg, req)
	done.Usage = usage
	if err != nil {
		done.Failed = true
		done.FailReason = "provider_error"
		done.FailMessage = err.Error()
		return done
	}
	out, perr := r.ParseVisionOutput(spec.OutputSchema, raw, critMin)
	if perr == nil {
		done.Result = &out.Result
		done.AlarmDowngraded = out.Downgraded
		return done
	}
	repairReq := req
	repairReq.Images = nil
	fixed, repairUsage, rerr := provider.RepairVisionOutput(ctx, cfg, repairReq, raw, perr.Error())
	done.RepairUsage = &repairUsage
	if rerr == nil {
		if out, perr = r.ParseVisionOutput(spec.OutputSchema, fixed, critMin); perr == nil {
			done.Result = &out.Result
			done.AlarmDowngraded = out.Downgraded
			done.Repaired = true
			return done
		}
		raw = fixed
	}
	if spec.FallbackOnInvalid {
		text := strings.TrimSpace(string(raw))
		if text != "" {
			done.Failed = true
			done.FailReason = "schema_fallback"
			done.FailMessage = "模型输出未通过格式校验，已保留文本结果"
			done.FallbackText = text
			return done
		}
	}
	done.Failed = true
	done.FailReason = "invalid_format"
	done.FailMessage = perr.Error()
	return done
}

func usageTokens(u r.CallUsage) int64 {
	if u.Total != nil && *u.Total > 0 {
		return *u.Total
	}
	var sum int64
	if u.Input != nil {
		sum += *u.Input
	}
	if u.Output != nil {
		sum += *u.Output
	}
	return sum
}

func isActiveAlarm(level string) bool {
	return level == r.AlarmLevelWarning || level == r.AlarmLevelCritical
}

func classifyVerdict(cas visionEvalCase, level, alarmType string, parsed bool) string {
	if !parsed {
		if cas.ExpectAlarm {
			return "FN"
		}
		return "MISMATCH"
	}
	gotAlarm := isActiveAlarm(level)
	if cas.ExpectAlarm && !gotAlarm {
		return "FN"
	}
	if !cas.ExpectAlarm && gotAlarm {
		return "FP"
	}
	if len(cas.ExpectedLevels) > 0 && !slices.Contains(cas.ExpectedLevels, level) {
		return "MISMATCH"
	}
	if len(cas.ExpectedTypes) > 0 && gotAlarm && !slices.Contains(cas.ExpectedTypes, strings.ToLower(strings.TrimSpace(alarmType))) {
		return "MISMATCH"
	}
	return "PASS"
}

func formatExpected(cas visionEvalCase) string {
	base := "无告警"
	if cas.ExpectAlarm {
		base = "告警"
	}
	parts := []string{base}
	if len(cas.ExpectedLevels) > 0 {
		parts = append(parts, "level∈["+strings.Join(cas.ExpectedLevels, "/")+"]")
	}
	if len(cas.ExpectedTypes) > 0 {
		parts = append(parts, "type∈["+strings.Join(cas.ExpectedTypes, "/")+"]")
	}
	return strings.Join(parts, " ")
}

func sanitizeEvalKey(s string) string {
	var b strings.Builder
	for _, ch := range s {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' {
			b.WriteRune(ch)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "case"
	}
	return b.String()
}

func runVisionEvalBatch(
	ctx context.Context,
	provider r.VisionProvider,
	storage *objstore.Client,
	cfg r.Config,
	baseDir string,
	manifest visionEvalManifest,
	modelOverride string,
	criticalOverride *float64,
	concurrency int,
) ([]visionEvalRow, visionEvalSummary) {
	if concurrency <= 0 {
		concurrency = 2
	}
	rows := make([]visionEvalRow, len(manifest.Cases))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, cas := range manifest.Cases {
		wg.Add(1)
		go func(idx int, c visionEvalCase) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rows[idx] = runSingleVisionEvalCase(ctx, provider, storage, cfg, baseDir, manifest, c, modelOverride, criticalOverride)
		}(i, cas)
	}
	wg.Wait()

	crit := r.DefaultCriticalMinConfidence
	if manifest.CriticalMinConfidence != nil {
		crit = *manifest.CriticalMinConfidence
	}
	if criticalOverride != nil {
		crit = *criticalOverride
	}
	model := modelOverride
	if model == "" {
		model = r.DefaultImageScheme().Model
	}
	transport := "VisionProvider (local EXIF-stripped data URLs)"
	if storage != nil && storage.Enabled() {
		transport = "PoolVision imageBatchLLMPipeline (OSS presigned URLs)"
	}

	summary := visionEvalSummary{
		Model:          model,
		BaseURL:        cfg.EffectiveVisionBaseURL(),
		CriticalMin:    crit,
		Transport:      transport,
		Concurrency:    concurrency,
		GeneratedAtUTC: time.Now().UTC().Format(time.RFC3339),
		Total:          len(rows),
	}
	var totalLatency int64
	for _, row := range rows {
		totalLatency += row.LatencyMS
		summary.TotalTokens += row.TotalTokens
		if row.Repaired {
			summary.Repaired++
		}
		if row.AlarmDowngraded {
			summary.Downgraded++
		}
		switch row.Verdict {
		case "PASS":
			summary.Passed++
		case "FP":
			summary.FalsePositives++
		case "FN":
			summary.FalseNegatives++
		case "MISMATCH":
			summary.Mismatches++
		default:
			summary.Errors++
		}
	}
	if summary.Total > 0 {
		summary.AvgLatencyMS = totalLatency / int64(summary.Total)
	}
	return rows, summary
}

func writeVisionEvalReports(outDir string, rows []visionEvalRow, sum visionEvalSummary) (string, string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", "", err
	}
	mdPath := filepath.Join(outDir, "eval-report.md")
	csvPath := filepath.Join(outDir, "eval-report.csv")

	var md bytes.Buffer
	md.WriteString("# 多图识别（AI 识图）真实视觉模型评估报告\n\n")
	md.WriteString("> 安全声明：AI 识图与安全警告结果仅供参考，**该功能不能替代烟雾报警器等专业安防设备**。\n\n")
	md.WriteString("## 1. 评估配置与汇总\n\n")
	md.WriteString("| 指标 | 值 |\n|---|---|\n")
	fmt.Fprintf(&md, "| 生成时间 (UTC) | %s |\n", sum.GeneratedAtUTC)
	fmt.Fprintf(&md, "| 模型 | `%s` |\n", sum.Model)
	fmt.Fprintf(&md, "| 接口地址 | `%s` |\n", sum.BaseURL)
	fmt.Fprintf(&md, "| 执行链路 | %s（并发 %d） |\n", sum.Transport, sum.Concurrency)
	fmt.Fprintf(&md, "| `critical` 置信度门槛 | %.2f |\n", sum.CriticalMin)
	fmt.Fprintf(&md, "| 样本总数 / 符合预期 | %d / %d（%.1f%%） |\n", sum.Total, sum.Passed, pct(sum.Passed, sum.Total))
	fmt.Fprintf(&md, "| **误报数（FP）** | **%d** |\n", sum.FalsePositives)
	fmt.Fprintf(&md, "| **漏报数（FN）** | **%d** |\n", sum.FalseNegatives)
	fmt.Fprintf(&md, "| 等级或类型不匹配（MISMATCH） | %d |\n", sum.Mismatches)
	fmt.Fprintf(&md, "| 调用或解析失败（ERROR） | %d |\n", sum.Errors)
	fmt.Fprintf(&md, "| 自动纠错 / 严重警告降级 | %d / %d |\n", sum.Repaired, sum.Downgraded)
	fmt.Fprintf(&md, "| 总 Token / 平均耗时 | %d / %d ms |\n\n", sum.TotalTokens, sum.AvgLatencyMS)

	md.WriteString("## 2. 逐条评估明细\n\n")
	md.WriteString("| ID | 分类 | 图片 | 方案 | 状态 | alarm 等级 | alarm 类型 | 置信度 | 纠错/降级 | 期望 | 判定 | summary | speech_text | 耗时(ms) | Token | 错误 |\n")
	md.WriteString("|---|---|---|---|---|---|---|---:|---|---|---|---|---|---:|---:|---|\n")
	for _, row := range rows {
		flags := fmt.Sprintf("%t/%t", row.Repaired, row.AlarmDowngraded)
		fmt.Fprintf(&md, "| %s | %s | %s | %s | %s | %s | %s | %.2f | %s | %s | **%s** | %s | %s | %d | %d | %s |\n",
			mdCell(row.ID), mdCell(row.Category), mdCell(row.Files), mdCell(row.Scheme), mdCell(row.Status),
			mdCell(row.AlarmLevel), mdCell(row.AlarmType), row.Confidence, flags, mdCell(row.Expected),
			mdCell(row.Verdict), mdCell(row.Summary), mdCell(row.SpeechText), row.LatencyMS, row.TotalTokens, mdCell(row.Error))
	}
	if err := os.WriteFile(mdPath, md.Bytes(), 0o644); err != nil {
		return "", "", err
	}

	var csvBuf bytes.Buffer
	w := csv.NewWriter(&csvBuf)
	_ = w.Write([]string{
		"id", "category", "files", "scheme", "status", "alarm_level", "alarm_type", "confidence",
		"repaired", "alarm_downgraded", "expected", "verdict", "summary", "speech_text", "latency_ms", "total_tokens", "error",
	})
	for _, row := range rows {
		_ = w.Write([]string{
			row.ID, row.Category, row.Files, row.Scheme, row.Status, row.AlarmLevel, row.AlarmType,
			fmt.Sprintf("%.2f", row.Confidence), strconv.FormatBool(row.Repaired), strconv.FormatBool(row.AlarmDowngraded),
			row.Expected, row.Verdict, row.Summary, row.SpeechText, strconv.FormatInt(row.LatencyMS, 10),
			strconv.FormatInt(row.TotalTokens, 10), row.Error,
		})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(csvPath, csvBuf.Bytes(), 0o644); err != nil {
		return "", "", err
	}
	return mdPath, csvPath, nil
}

func pct(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) * 100 / float64(total)
}

func mdCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	return strings.TrimSpace(s)
}

func optionalEvalStorage() (*objstore.Client, bool, error) {
	ep := strings.TrimSpace(os.Getenv("VISION_EVAL_OSS_ENDPOINT"))
	if ep == "" {
		return nil, false, nil
	}
	cfg := objstore.DefaultConfig()
	cfg.Enabled = true
	cfg.Endpoint = ep
	cfg.Region = strings.TrimSpace(os.Getenv("VISION_EVAL_OSS_REGION"))
	cfg.Bucket = strings.TrimSpace(os.Getenv("VISION_EVAL_OSS_BUCKET"))
	cfg.KeyPrefix = strings.TrimSpace(os.Getenv("VISION_EVAL_OSS_PREFIX"))
	if cfg.KeyPrefix == "" {
		cfg.KeyPrefix = "vision-eval"
	}
	cfg.AccessKeyID = strings.TrimSpace(os.Getenv("VISION_EVAL_OSS_AK"))
	cfg.AccessKeySecret = strings.TrimSpace(os.Getenv("VISION_EVAL_OSS_SK"))
	cfg.ForcePathStyle = strings.EqualFold(strings.TrimSpace(os.Getenv("VISION_EVAL_OSS_PATH_STYLE")), "true")
	client, err := objstore.New(cfg)
	if err != nil {
		return nil, false, err
	}
	return client, true, nil
}

// TestEvalRealVisionModel is opt-in and skipped by default.
// Run via scripts/eval-vision-model.sh after setting DASHSCOPE_API_KEY and a
// local manifest.json. The API key is never written to files, logs, or reports.
func TestEvalRealVisionModel(t *testing.T) {
	if os.Getenv("VISION_EVAL_RUN") != "1" {
		t.Skip("set VISION_EVAL_RUN=1 (or use scripts/eval-vision-model.sh) to evaluate a real vision model")
	}
	apiKey := strings.TrimSpace(os.Getenv("DASHSCOPE_API_KEY"))
	if apiKey == "" {
		t.Fatal("DASHSCOPE_API_KEY environment variable is required")
	}
	manifestPath := strings.TrimSpace(os.Getenv("VISION_EVAL_MANIFEST"))
	if manifestPath == "" {
		if dir := strings.TrimSpace(os.Getenv("VISION_EVAL_DIR")); dir != "" {
			manifestPath = filepath.Join(dir, "manifest.json")
		}
	}
	if manifestPath == "" {
		t.Fatal("VISION_EVAL_MANIFEST or VISION_EVAL_DIR is required")
	}
	manifest, baseDir, err := loadEvalManifest(manifestPath)
	if err != nil {
		t.Fatalf("load eval manifest: %v", err)
	}
	cfg := r.DefaultConfig()
	cfg.APIKey = apiKey
	if baseURL := strings.TrimSpace(os.Getenv("DASHSCOPE_BASE_URL")); baseURL != "" {
		cfg.BaseURL = baseURL
	}
	var critOverride *float64
	if rawCrit := strings.TrimSpace(os.Getenv("VISION_EVAL_CRITICAL_MIN")); rawCrit != "" {
		v, err := strconv.ParseFloat(rawCrit, 64)
		if err != nil || v < 0 || v > 1 {
			t.Fatalf("invalid VISION_EVAL_CRITICAL_MIN %q", rawCrit)
		}
		critOverride = &v
	}
	concurrency := 2
	if rawConc := strings.TrimSpace(os.Getenv("VISION_EVAL_CONCURRENCY")); rawConc != "" {
		if n, err := strconv.Atoi(rawConc); err == nil && n > 0 && n <= 8 {
			concurrency = n
		}
	}
	storage, _, err := optionalEvalStorage()
	if err != nil {
		t.Fatalf("configure eval OSS storage: %v", err)
	}
	outDir := strings.TrimSpace(os.Getenv("VISION_EVAL_OUT"))
	if outDir == "" {
		outDir = filepath.Join("..", "..", "..", "output", "image-recognition", "real-model-eval")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(len(manifest.Cases))*150*time.Second+30*time.Second)
	defer cancel()
	rows, sum := runVisionEvalBatch(ctx, New(), storage, cfg, baseDir, manifest, os.Getenv("VISION_EVAL_MODEL"), critOverride, concurrency)
	mdPath, csvPath, err := writeVisionEvalReports(outDir, rows, sum)
	if err != nil {
		t.Fatalf("write eval reports: %v", err)
	}
	t.Logf("Vision eval complete: total=%d pass=%d FP=%d FN=%d mismatch=%d err=%d tokens=%d",
		sum.Total, sum.Passed, sum.FalsePositives, sum.FalseNegatives, sum.Mismatches, sum.Errors, sum.TotalTokens)
	t.Logf("Reports written: md=%s csv=%s", mdPath, csvPath)
}

type stubEvalVisionProvider struct{}

func (stubEvalVisionProvider) AnalyzeImages(_ context.Context, _ r.Config, req r.VisionRequest) (json.RawMessage, r.CallUsage, error) {
	inTok, outTok := int64(300), int64(90)
	usage := r.CallUsage{Model: req.Model, Input: &inTok, Output: &outTok}
	switch req.Question {
	case "fire_ok":
		return json.RawMessage(`{"summary":"灶台旁可见明火蔓延","speech_text":"检测到异常明火，请立即检查","alarm":{"level":"critical","type":"fire","reason":"清晰火苗与浓烟","confidence":0.92},"labels":["明火"],"details":{"answer":"存在明火","points":["立即确认"]}}`), usage, nil
	case "candle_fp":
		return json.RawMessage(`{"summary":"桌面可见火焰","speech_text":"检测到火焰","alarm":{"level":"warning","type":"fire","reason":"将蜡烛误判为火情","confidence":0.65},"labels":["火焰"],"details":{"answer":"蜡烛","points":[]}}`), usage, nil
	case "fall_fn":
		return json.RawMessage(`{"summary":"地面有一位老人躺着","speech_text":"客厅地面有人躺着","alarm":{"level":"none","type":"","reason":"","confidence":0},"labels":["客厅"],"details":{"answer":"未报警","points":[]}}`), usage, nil
	case "repair_downgrade":
		return json.RawMessage(`not valid json`), usage, nil
	default:
		return json.RawMessage(`{"summary":"画面正常","speech_text":"当前画面正常","alarm":{"level":"none","type":"","reason":"","confidence":0},"labels":["正常"],"details":{"answer":"正常","points":[]}}`), usage, nil
	}
}

func (stubEvalVisionProvider) RepairVisionOutput(_ context.Context, _ r.Config, req r.VisionRequest, _ []byte, _ string) (json.RawMessage, r.CallUsage, error) {
	inTok, outTok := int64(120), int64(60)
	usage := r.CallUsage{Model: req.Model, Input: &inTok, Output: &outTok}
	return json.RawMessage(`{"summary":"疑似摔倒","speech_text":"检测到疑似摔倒","alarm":{"level":"critical","type":"fall","reason":"置信度略低","confidence":0.70},"labels":["摔倒"],"details":{"answer":"疑似摔倒","points":[]}}`), usage, nil
}

func makeEvalTestPNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestVisionEvalHarnessOffline(t *testing.T) {
	// Verify the checked-in template JSON parses cleanly.
	tplPath := filepath.Join("..", "..", "testdata", "vision-eval", "manifest.example.json")
	if _, _, err := loadEvalManifest(tplPath); err != nil {
		t.Fatalf("manifest.example.json must be valid: %v", err)
	}

	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "sample.png")
	if err := os.WriteFile(imgPath, makeEvalTestPNG(t, color.RGBA{220, 60, 40, 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := visionEvalManifest{
		DefaultScheme: "general",
		Cases: []visionEvalCase{
			{ID: "c1", Category: "fire_real", Files: []string{"sample.png"}, Question: "fire_ok", ExpectAlarm: true, ExpectedLevels: []string{"critical"}, ExpectedTypes: []string{"fire"}},
			{ID: "c2", Category: "candle", Files: []string{"sample.png"}, Question: "candle_fp", ExpectAlarm: false, ExpectedLevels: []string{"none", "info"}},
			{ID: "c3", Category: "fall", Files: []string{"sample.png"}, Question: "fall_fn", ExpectAlarm: true, ExpectedLevels: []string{"warning", "critical"}, ExpectedTypes: []string{"fall"}},
			{ID: "c4", Category: "fall", Files: []string{"sample.png"}, Question: "repair_downgrade", ExpectAlarm: true, ExpectedLevels: []string{"warning"}, ExpectedTypes: []string{"fall"}},
			{ID: "c5", Category: "normal", Files: []string{"sample.png"}, Question: "normal", ExpectAlarm: false, ExpectedLevels: []string{"none"}},
		},
	}

	sentinelKey := "sk-NEVER-LEAK-THIS-SECRET-KEY-987654"
	cfg := r.DefaultConfig()
	cfg.APIKey = sentinelKey

	// 1. Local data-URL VisionProvider mode.
	rows, sum := runVisionEvalBatch(context.Background(), stubEvalVisionProvider{}, nil, cfg, tmpDir, manifest, "qwen3-vl-plus", nil, 2)
	if sum.Total != 5 || sum.Passed != 3 || sum.FalsePositives != 1 || sum.FalseNegatives != 1 || sum.Errors != 0 {
		t.Fatalf("unexpected eval summary: %+v", sum)
	}
	if sum.Repaired != 1 || sum.Downgraded != 1 {
		t.Fatalf("expected 1 repair and 1 downgrade, got %+v", sum)
	}
	outDir := filepath.Join(tmpDir, "out")
	mdPath, csvPath, err := writeVisionEvalReports(outDir, rows, sum)
	if err != nil {
		t.Fatalf("write reports: %v", err)
	}
	mdBytes, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatal(err)
	}
	csvBytes, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"md": string(mdBytes), "csv": string(csvBytes)} {
		if strings.Contains(content, sentinelKey) {
			t.Fatalf("%s report leaked API key!", name)
		}
	}
	if !strings.Contains(string(mdBytes), "不能替代烟雾报警器等专业安防设备") || !strings.Contains(string(mdBytes), "| **误报数（FP）** | **1** |") {
		t.Fatalf("markdown report missing disclaimer or FP summary:\n%s", string(mdBytes))
	}

	// 2. PoolVision imageBatchLLMPipeline mode with mock S3/OSS server.
	var mu sync.Mutex
	objs := map[string][]byte{}
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		key := strings.TrimPrefix(req.URL.Path, "/")
		switch req.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			objs[key] = b
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			mu.Lock()
			delete(objs, key)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer s3.Close()
	ossCfg := objstore.DefaultConfig()
	ossCfg.Enabled = true
	ossCfg.Endpoint = s3.URL
	ossCfg.Region = "cn-shanghai"
	ossCfg.Bucket = "eval-bucket"
	ossCfg.KeyPrefix = "eval"
	ossCfg.ForcePathStyle = true
	ossCfg.AccessKeyID = "test-ak"
	ossCfg.AccessKeySecret = "test-sk"
	ossClient, err := objstore.New(ossCfg)
	if err != nil {
		t.Fatalf("objstore.New: %v", err)
	}
	poolManifest := visionEvalManifest{
		DefaultScheme: "general",
		Cases:         []visionEvalCase{manifest.Cases[0]},
	}
	poolRows, poolSum := runVisionEvalBatch(context.Background(), stubEvalVisionProvider{}, ossClient, cfg, tmpDir, poolManifest, "qwen3-vl-plus", nil, 1)
	if poolSum.Passed != 1 || len(poolRows) != 1 || poolRows[0].AlarmLevel != "critical" {
		t.Fatalf("PoolVision pipeline eval failed: sum=%+v rows=%+v", poolSum, poolRows)
	}
	mu.Lock()
	remaining := len(objs)
	mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected temporary eval OSS objects cleaned up, remaining=%d", remaining)
	}
}

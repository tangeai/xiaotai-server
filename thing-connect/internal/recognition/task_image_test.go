package recognition

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func uploads(n int, rawBytes int64, container string) []ImageUpload {
	out := make([]ImageUpload, n)
	for i := range out {
		out[i] = ImageUpload{Seq: i + 1, RawBytes: rawBytes, RawContainer: container, RawSHA256: "h", SanitizedImage: SanitizedImage{Bytes: rawBytes - 100}}
	}
	return out
}

func imagePolicy() Policy {
	p := DefaultPolicy()
	p.Enabled = true
	p.Revision = 3
	return p
}

func enabledImageScheme() Scheme {
	sc := imageScheme()
	sc.ID, sc.Version, sc.Enabled = "img-1", 4, true
	return sc
}

func newImageSnap(t *testing.T, ups []ImageUpload, usage Usage) (Snapshot, error) {
	t.Helper()
	return NewImageSnapshot("dev-1", "pub-1", ImageSnapshotRequest{
		ID: "req-1", Revision: 3, Question: "这是什么？", Trigger: TriggerVoice, Uploads: ups,
		Context: ImageContext{ReceivedAt: time.Unix(1_800_000_000, 0), DeviceName: "客厅"},
	}, imagePolicy(), enabledImageScheme(), usage, time.Unix(1_800_000_000, 0).UTC())
}

func TestNewImageSnapshotFreezesVersionsContextAndRetention(t *testing.T) {
	v, err := newImageSnap(t, uploads(3, 1<<20, ContainerJPEG), Usage{})
	if err != nil {
		t.Fatal(err)
	}
	x := v.Task.Results[0]
	if v.Task.Pipeline != PipelineImageBatchLLM || v.Task.MediaType != "image" || v.Task.MediaCount != 3 || v.Task.Status != "queued" {
		t.Fatalf("task: %+v", v.Task)
	}
	if x.SchemeID != "img-1" || x.SchemeVersion != 4 || x.SchemaVersion != 1 || x.Vision == nil || x.Vision.SchemaVersion != 1 || x.Vision.OutputSchema == nil {
		t.Fatalf("frozen versions missing: %+v", x)
	}
	if v.Task.Question != "这是什么？" || v.Task.Trigger != TriggerVoice || v.Context == nil || v.Context.DeviceName != "客厅" {
		t.Fatalf("question/trigger/context: %+v %+v", v.Task, v.Context)
	}
	if v.Task.ResultExpiresAt == nil || v.Task.ResultExpiresAt.Sub(v.Task.CreatedAt) != 90*24*time.Hour {
		t.Fatalf("result retention: %+v", v.Task.ResultExpiresAt)
	}
	if v.NextStage(0) != StageVision {
		t.Fatalf("queued item must schedule the vision stage, got %q", v.NextStage(0))
	}
	// A later edit of the live scheme must not affect the frozen snapshot.
	raw, _ := json.Marshal(v)
	var back Snapshot
	if err := json.Unmarshal(raw, &back); err != nil || back.Schemes[0].Vision.SchemaVersion != 1 || back.Task.Results[0].Vision.OutputSchema.Title != v.Schemes[0].Vision.OutputSchema.Title {
		t.Fatalf("snapshot roundtrip: %v", err)
	}
}

func TestNewImageSnapshotEnforcesLimitsAndBothQuotas(t *testing.T) {
	cases := []struct {
		name  string
		ups   []ImageUpload
		usage Usage
		want  error
	}{
		{"too many files", uploads(10, 1<<20, ContainerJPEG), Usage{}, ErrInvalid},
		{"empty", nil, Usage{}, ErrInvalid},
		{"file too large", uploads(1, 5<<20, ContainerJPEG), Usage{}, ErrTooLarge},
		{"batch too large", uploads(9, 4<<20, ContainerJPEG), Usage{}, ErrTooLarge},
		{"count quota", uploads(1, 1<<20, ContainerJPEG), Usage{Used: 100}, ErrQuota},
		{"image quota", uploads(2, 1<<20, ContainerJPEG), Usage{ImageCount: 299}, ErrQuota},
	}
	for _, c := range cases {
		if _, err := newImageSnap(t, c.ups, c.usage); !errors.Is(err, c.want) {
			t.Errorf("%s: want %v got %v", c.name, c.want, err)
		}
	}
	if _, err := newImageSnap(t, uploads(2, 1<<20, ContainerJPEG), Usage{Used: 99, ImageCount: 298}); err != nil {
		t.Fatalf("exactly reaching both limits must pass: %v", err)
	}
	// Scheme restricted to jpeg rejects png.
	sc := enabledImageScheme()
	sc.Vision.Formats = []string{ContainerJPEG}
	if _, err := NewImageSnapshot("d", "p", ImageSnapshotRequest{ID: "r", Revision: 3, Uploads: uploads(1, 1<<20, ContainerPNG)}, imagePolicy(), sc, Usage{}, time.Now()); !errors.Is(err, ErrUnsupportedMedia) {
		t.Fatalf("format switch ignored: %v", err)
	}
	// Policy / scheme state.
	p := imagePolicy()
	p.Revision = 9
	if _, err := NewImageSnapshot("d", "p", ImageSnapshotRequest{ID: "r", Revision: 3, Uploads: uploads(1, 1<<20, ContainerJPEG)}, p, enabledImageScheme(), Usage{}, time.Now()); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	off := enabledImageScheme()
	off.Enabled = false
	if _, err := NewImageSnapshot("d", "p", ImageSnapshotRequest{ID: "r", Revision: 3, Uploads: uploads(1, 1<<20, ContainerJPEG)}, imagePolicy(), off, Usage{}, time.Now()); !errors.Is(err, ErrConflict) {
		t.Fatalf("disabled scheme: %v", err)
	}
	audio := DefaultMeetingScheme()
	audio.ID, audio.Enabled = "m", true
	if _, err := NewImageSnapshot("d", "p", ImageSnapshotRequest{ID: "r", Revision: 3, Uploads: uploads(1, 1<<20, ContainerJPEG)}, imagePolicy(), audio, Usage{}, time.Now()); !errors.Is(err, ErrConflict) {
		t.Fatalf("pipeline mismatch: %v", err)
	}
}

func completeVisionWith(t *testing.T, mutate func(*Completion)) (Snapshot, string) {
	t.Helper()
	v, err := newImageSnap(t, uploads(2, 1<<20, ContainerJPEG), Usage{})
	if err != nil {
		t.Fatal(err)
	}
	v.Start(0, StageVision)
	if v.Task.Results[0].Vision.Status != "processing" || v.Task.Revision != 2 {
		t.Fatalf("start: %+v", v.Task.Results[0].Vision)
	}
	done := Completion{Work: Work{ItemIndex: 0, Stage: StageVision}}
	mutate(&done)
	status := v.Complete(done)
	return v, status
}

func TestSnapshotCompleteVisionOutcomes(t *testing.T) {
	ok := Result{Summary: "s", SpeechText: "播报", Alarm: true, AlarmInfo: &Alarm{Level: AlarmLevelWarning, Type: "fire", Confidence: 0.9}, Labels: []string{}, Details: map[string]any{"a": "b"}}

	v, st := completeVisionWith(t, func(c *Completion) { c.Result, c.Repaired, c.AlarmDowngraded = &ok, true, true })
	if st != "succeeded" || v.Task.Status != "succeeded" || v.Task.Results[0].OverallStatus != "succeeded" || !v.Task.Results[0].Vision.Repaired || !v.Task.Results[0].Vision.AlarmDowngraded {
		t.Fatalf("success: %+v %s", v.Task, st)
	}
	if v.Task.Results[0].Result.AlarmInfo.Level != AlarmLevelWarning || v.Internal[0] == nil {
		t.Fatal("result not recorded")
	}

	v, _ = completeVisionWith(t, func(c *Completion) { c.Failed, c.FailReason, c.FailMessage = true, "invalid_format", "格式不符" })
	if v.Task.Status != "failed" || v.Task.Results[0].Vision.Reason != "invalid_format" || v.Task.Results[0].Result != nil || v.Task.Results[0].Error == nil {
		t.Fatalf("default failure: %+v", v.Task)
	}

	v, st = completeVisionWith(t, func(c *Completion) {
		c.Failed, c.FailReason, c.FailMessage, c.FallbackText = true, "schema_fallback", "已保留文本", `{"summary":"画面正常，未发现异常","url":"https://evil.test","phone":"13800138000"`
	})
	x := v.Task.Results[0]
	if st != "succeeded" || v.Task.Status != "partial_failed" || x.OverallStatus != "partial_failed" || x.Result == nil || !strings.Contains(x.Result.Summary, "画面正常") || x.Result.AlarmInfo == nil || x.Result.AlarmInfo.Level != AlarmLevelInfo || x.Result.AlarmInfo.Type != "unverified" || x.Result.AlarmInfo.Reason == "" || x.Vision.FallbackText == "" || x.Vision.Status != "fallback" {
		t.Fatalf("fallback must be partial_failed with unverified info alarm and kept text: %+v %s", v.Task, st)
	}
	if x.Result.SpeechText != fallbackUnverifiedSpeechText {
		t.Fatalf("fallback speech_text must use fixed safe wording, got %q", x.Result.SpeechText)
	}
	if strings.Contains(x.Result.SpeechText, "未发现异常") || strings.Contains(x.Result.SpeechText, "evil.test") || strings.Contains(x.Result.SpeechText, "13800138000") || strings.Contains(x.Result.SpeechText, "{") {
		t.Fatalf("fallback speech_text must never speak unvalidated model JSON/text: %q", x.Result.SpeechText)
	}

	v, _ = completeVisionWith(t, func(c *Completion) { c.Failed, c.Unknown, c.FailReason = true, true, "submission_uncertain" })
	if v.Task.Status != "unknown" || v.Task.Results[0].Vision.Status != "unknown" {
		t.Fatalf("unknown: %+v", v.Task)
	}

	next := time.Now().Add(time.Second)
	v, _ = completeVisionWith(t, func(c *Completion) { c.Requeue, c.NextAt = true, &next })
	if v.Task.Status != "processing" || v.NextStage(0) != StageVision || v.Task.Results[0].Vision.Status != "queued" {
		t.Fatalf("requeue keeps the stage pending: %+v", v.Task)
	}
}

func TestSnapshotExpireAndCancelImage(t *testing.T) {
	v, _ := newImageSnap(t, uploads(1, 1<<20, ContainerJPEG), Usage{})
	v.Start(0, StageVision)
	v.Expire()
	x := v.Task.Results[0]
	if v.Task.Status != "unknown" || x.Status != "unknown" || x.Vision.Status != "unknown" || x.OverallStatus != "unknown" {
		t.Fatalf("lease expiry must become unknown, never re-run: %+v", v.Task)
	}
	if v.NextStage(0) != "" {
		t.Fatal("unknown task must not schedule another call")
	}

	c, _ := newImageSnap(t, uploads(1, 1<<20, ContainerJPEG), Usage{})
	c.Cancel()
	if c.Task.Status != "cancelled" || c.Task.Results[0].Vision.Status != "cancelled" || c.NextStage(0) != "" {
		t.Fatalf("cancel: %+v", c.Task)
	}
}

func TestImageAlarmNeverTriggersWeChatNotification(t *testing.T) {
	v, _ := completeVisionWith(t, func(c *Completion) {
		c.Result = &Result{Summary: "起火", Alarm: true, AlarmInfo: &Alarm{Level: AlarmLevelCritical, Confidence: 0.95}, Labels: []string{"火"}, Details: map[string]any{}}
	})
	if _, ok := v.AlarmNotification(0, StageVision); ok {
		t.Fatal("phase one records alarms in the result only; no push")
	}
}

func TestImageSchemeValidationAndDefaults(t *testing.T) {
	for _, sc := range DefaultImageSchemes() {
		sc = sc.Normalize()
		if err := ValidateScheme(sc); err != nil {
			t.Fatalf("preset %s invalid: %v", sc.ID, err)
		}
		if !sc.OwnerOnly || sc.Vision.SchemaVersion != 1 || sc.EffectiveRetention().MediaDays != 30 || sc.EffectiveRetention().ResultDays != 90 {
			t.Fatalf("preset %s defaults: %+v", sc.ID, sc)
		}
	}
	bare := Scheme{Name: "n", Pipeline: PipelineImageBatchLLM, Model: "qwen3-vl-plus", Prompt: "p", Vision: &VisionConfig{OutputSchema: detailsSpec()}}.Normalize()
	if bare.Limits.MaxBatchFiles != 9 || bare.Limits.MaxFileBytes != 4<<20 || bare.Limits.MaxBatchBytes != 24<<20 || bare.Vision.criticalMin() != 0.8 || bare.Vision.urlTTL() != 300*time.Second {
		t.Fatalf("defaults: %+v %+v", bare.Limits, bare.Vision)
	}
	if err := ValidateScheme(bare); err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(*Scheme){
		"batch files over hard cap": func(s *Scheme) { s.Limits.MaxBatchFiles = 17 },
		"file over hard cap":        func(s *Scheme) { s.Limits.MaxFileBytes = 11 << 20 },
		"batch over 24MiB":          func(s *Scheme) { s.Limits.MaxBatchBytes = 25 << 20 },
		"batch below file":          func(s *Scheme) { s.Limits.MaxBatchBytes = 1 << 20 },
		"ttl too short":             func(s *Scheme) { s.Vision.URLTTLSeconds = 30 },
		"ttl too long":              func(s *Scheme) { s.Vision.URLTTLSeconds = 601 },
		"bad confidence":            func(s *Scheme) { c := 1.5; s.Vision.CriticalMinConfidence = &c },
		"unknown format":            func(s *Scheme) { s.Vision.Formats = []string{"gif"} },
		"unknown batch mode":        func(s *Scheme) { s.Vision.BatchMode = "per_image_aggregate" },
		"bad output schema":         func(s *Scheme) { s.Vision.OutputSchema = FormatSpec{Title: "x"} },
		"empty prompt":              func(s *Scheme) { s.Prompt = " " },
		"bad model name":            func(s *Scheme) { s.Model = "bad model!" },
		"audio media type":          func(s *Scheme) { s.MediaType = "audio" },
		"retention inverted":        func(s *Scheme) { s.Retention = &RetentionConfig{MediaDays: 30, ResultDays: 10} },
	}
	for name, mut := range mutations {
		sc := DefaultImageScheme().Normalize()
		mut(&sc)
		if err := ValidateScheme(sc); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid got %v", name, err)
		}
	}
}

func TestRawMeetingSchemesKeepPrivacyMarker(t *testing.T) {
	sc := DefaultMeetingScheme()
	sc.OwnerOnly = false
	if !sc.Normalize().OwnerOnly {
		t.Fatal("audio_asr_llm keeps its private-by-design invariant through Normalize")
	}
	direct := Scheme{Pipeline: PipelineAudioDirect}.Normalize()
	if direct.OwnerOnly {
		t.Fatal("audio_direct must not become owner-only")
	}
	img := DefaultImageScheme()
	img.OwnerOnly = false
	if img.Normalize().OwnerOnly {
		t.Fatal("administrators can switch owner_only off for image schemes")
	}
}

func TestUserSchemeProjectsGuestPermissions(t *testing.T) {
	for _, sc := range []Scheme{DefaultMeetingScheme(), DefaultImageScheme(), {Pipeline: PipelineAudioDirect}} {
		public := UserScheme(sc)
		if public.OwnerOnly || public.Prompt != "" || (public.Summary != nil && public.Summary.Prompt != "") {
			t.Fatalf("unexpected metadata for %s", sc.Pipeline)
		}
		if sc.Pipeline != PipelineAudioDirect && !sc.OwnerOnly {
			t.Fatalf("snapshot privacy changed for %s", sc.Pipeline)
		}
	}
	if !UserScheme(Scheme{OwnerOnly: true}).OwnerOnly {
		t.Fatal("private sound type is not shareable")
	}
	raw, err := json.Marshal(State{IsOwner: false})
	if err != nil || !strings.Contains(string(raw), `"is_owner":false`) {
		t.Fatalf("missing guest indicator: %s %v", raw, err)
	}
}

func TestStagePoolIsolatesVisionFromFastAndAsync(t *testing.T) {
	if StagePool(StageVision) != PoolVision || StagePool("summary") != PoolFast || StagePool("analysis") != PoolFast || StagePool("asr_poll") != PoolAsync {
		t.Fatal("pool classification changed")
	}
}

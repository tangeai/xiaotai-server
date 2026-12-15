package recognition

import (
	"errors"
	"testing"
	"time"
)

func taskFixture(t *testing.T, modes ...string) Snapshot {
	t.Helper()
	schemes := make([]Scheme, len(modes))
	for i, mode := range modes {
		schemes[i] = Scheme{ID: mode, Version: 1, Enabled: true, OutputMode: mode, Limits: Limits{MaxFileBytes: 5 << 20, MaxAudioSeconds: 10}}
	}
	p := DefaultPolicy()
	p.Enabled = true
	v, err := NewSnapshot("device", Request{ID: "request", Data: wav(1)}, p, schemes, Usage{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestTaskOutputModesAndStageOrder(t *testing.T) {
	for _, mode := range []string{"text", "audio", "text_audio"} {
		t.Run(mode, func(t *testing.T) {
			v := taskFixture(t, mode)
			if v.NextStage(0) != "analysis" {
				t.Fatal("analysis must be first")
			}
			v.Start(0, "analysis")
			if v.Task.Status != "processing" || v.Task.Revision != 2 {
				t.Fatal("claim transition")
			}
			result := &Result{Summary: "声音", Labels: []string{}, Details: map[string]any{}}
			v.Complete(Completion{Work: Work{ItemIndex: 0, Stage: "analysis"}, Result: result})
			public := v.PublicTask()
			if (public.Results[0].Result == nil) != (mode == "audio") || v.Internal[0] != result {
				t.Fatal("output visibility or internal speech source")
			}
			if mode == "text" {
				if v.NextStage(0) != "" || v.Task.Status != "succeeded" || public.Results[0].Speech.Status != "skipped" {
					t.Fatal("text must never synthesize")
				}
			} else {
				if v.NextStage(0) != "tts" || v.Task.Status != "processing" {
					t.Fatal("speech must follow successful analysis")
				}
				v.Start(0, "tts")
				v.Complete(Completion{Work: Work{ItemIndex: 0, Stage: "tts"}, Audio: []byte("wav")})
				if v.Task.Status != "succeeded" || v.Task.Results[0].Speech.URL != "/v1/recognition/requests/request/audio/item_1" {
					t.Fatal("speech completion")
				}
			}
		})
	}
}

func TestTaskFailureAndLeaseExpiry(t *testing.T) {
	for _, stage := range []string{"analysis", "tts"} {
		for _, unknown := range []bool{false, true} {
			v := taskFixture(t, "text_audio")
			if stage == "tts" {
				v.Complete(Completion{Work: Work{Stage: "analysis"}, Result: &Result{Summary: "text"}})
			}
			v.Complete(Completion{Work: Work{Stage: stage}, Failed: true, Unknown: unknown})
			want := "failed"
			if stage == "tts" {
				want = "partial_failed"
			}
			if unknown {
				want = "unknown"
			}
			if v.Task.Status != want || v.NextStage(0) != "" {
				t.Fatalf("stage=%s unknown=%v: %+v", stage, unknown, v.Task)
			}
		}
		v := taskFixture(t, "text_audio")
		if stage == "tts" {
			v.Complete(Completion{Work: Work{Stage: "analysis"}, Result: &Result{Summary: "text"}})
		}
		v.Start(0, stage)
		v.Expire()
		if v.Task.Status != "unknown" || v.NextStage(0) != "" {
			t.Fatal("expired work must not be retried")
		}
	}
	v := taskFixture(t, "text", "text_audio")
	v.DisableItem(0)
	if v.Task.Status != "queued" || v.NextStage(1) != "analysis" {
		t.Fatal("disabled item must allow following item")
	}
	v.Cancel()
	if v.Task.Status != "cancelled" || v.NextStage(1) != "" {
		t.Fatal("unbound task must be cancelled")
	}
}

func TestSubmissionPolicyQuotaAndLimits(t *testing.T) {
	p := DefaultPolicy()
	p.Enabled = true
	p.MonthlyLimit = 1
	p.Revision = 2
	req := Request{ID: "request", Revision: 2, Data: wav(1)}
	schemes := []Scheme{{Enabled: true, OutputMode: "text", Limits: Limits{MaxFileBytes: 5 << 20, MaxAudioSeconds: 10}}}
	tests := []struct {
		name   string
		change func(*Policy, *Request, *[]Scheme, *Usage)
		want   error
	}{
		{"disabled", func(p *Policy, _ *Request, _ *[]Scheme, _ *Usage) { p.Enabled = false }, ErrDisabled},
		{"forbidden", func(p *Policy, _ *Request, _ *[]Scheme, _ *Usage) { p.Allowed = false }, ErrDisabled},
		{"stale", func(_ *Policy, r *Request, _ *[]Scheme, _ *Usage) { r.Revision = 1 }, ErrConflict},
		{"quota", func(_ *Policy, _ *Request, _ *[]Scheme, u *Usage) { u.Used = 1 }, ErrQuota},
		{"empty", func(_ *Policy, _ *Request, s *[]Scheme, _ *Usage) { *s = nil }, ErrDisabled},
		{"oversize", func(_ *Policy, r *Request, _ *[]Scheme, _ *Usage) { r.Data = wav(11) }, ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, r, s, u := p, req, schemes, Usage{}
			tt.change(&p, &r, &s, &u)
			if _, err := NewSnapshot("d", r, p, s, u, time.Now()); !errors.Is(err, tt.want) {
				t.Fatalf("got %v want %v", err, tt.want)
			}
		})
	}
}

func TestTaskRemainsProcessingBetweenTypes(t *testing.T) {
	v := taskFixture(t, "text", "text")
	v.Aggregate()
	if v.Task.Status != "queued" {
		t.Fatal(v.Task.Status)
	}
	v.Start(0, "analysis")
	v.Complete(Completion{Work: Work{ItemIndex: 0, Stage: "analysis"}, Result: &Result{Summary: "声音"}})
	if v.Task.Status != "processing" {
		t.Fatal(v.Task.Status)
	}
	v.Task.Status = "queued"
	v.Aggregate()
	if v.Task.Status != "processing" {
		t.Fatal(v.Task.Status)
	}
	v.Start(1, "analysis")
	v.Complete(Completion{Work: Work{ItemIndex: 1, Stage: "analysis"}, Failed: true})
	if v.Task.Status != "partial_failed" {
		t.Fatal(v.Task.Status)
	}
}

func TestSnapshotReprocess(t *testing.T) {
	t.Run("audio_asr_llm reuses transcript and applies latest prompt and FormatSpec", func(t *testing.T) {
		oldScheme := DefaultMeetingScheme()
		oldScheme.ID = "meeting_1"
		oldScheme.Version = 1
		oldScheme.Enabled = true
		p := DefaultPolicy()
		p.Enabled = true
		p.Allowed = true
		snap, err := NewASRSnapshot("dev-1", "pub1", LongUploadRequest{ID: "req-1", Revision: p.Revision, SchemeID: oldScheme.ID, MediaType: "audio", FileBytes: 1024}, p, oldScheme, Usage{Month: "2026-12"}, 60000, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		snap.Task.Status = "partial_failed"
		snap.Task.Results[0].Status = "failed"
		snap.Task.Results[0].OverallStatus = "partial_failed"
		snap.Task.Results[0].ASR.Status = "succeeded"
		snap.Task.Results[0].SummaryStage.Status = "failed"

		latest := DefaultMeetingScheme()
		latest.ID = "meeting_1"
		latest.Version = 2
		latest.Enabled = true
		latest.Summary.Prompt = RichBriefPrompt
		latest.Summary.OutputSchema = DefaultRichBriefFormat()

		if err := snap.Reprocess(map[string]Scheme{"meeting_1": latest}, false, true); err != nil {
			t.Fatalf("Reprocess failed: %v", err)
		}
		if snap.NextStage(0) != "summary" {
			t.Fatalf("expected NextStage=summary, got %q", snap.NextStage(0))
		}
		if snap.Schemes[0].Summary.Prompt != RichBriefPrompt || snap.Task.Results[0].SummaryStage.OutputSchema.Title != "AI 深度纪要" {
			t.Fatalf("latest scheme was not applied to snapshot")
		}
		if snap.Task.Status != "processing" {
			t.Fatalf("expected task status processing, got %q", snap.Task.Status)
		}
	})

	t.Run("audio_asr_llm without transcript reruns from asr_submit when audio exists", func(t *testing.T) {
		sc := DefaultMeetingScheme()
		sc.ID = "meeting_1"
		sc.Version = 1
		sc.Enabled = true
		p := DefaultPolicy()
		p.Enabled = true
		p.Allowed = true
		snap, err := NewASRSnapshot("dev-1", "pub2", LongUploadRequest{ID: "req-2", Revision: p.Revision, SchemeID: sc.ID, MediaType: "audio", FileBytes: 1024}, p, sc, Usage{Month: "2026-12"}, 60000, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		snap.Task.Status = "failed"
		snap.Task.Results[0].ASR.Status = "failed"

		if err := snap.Reprocess(map[string]Scheme{"meeting_1": sc}, false, false); !errors.Is(err, ErrMediaUnavailable) {
			t.Fatalf("expected ErrMediaUnavailable, got %v", err)
		}
		if err := snap.Reprocess(map[string]Scheme{"meeting_1": sc}, true, false); err != nil {
			t.Fatalf("Reprocess with source audio failed: %v", err)
		}
		if snap.NextStage(0) != "asr_submit" || snap.Task.Status != "queued" {
			t.Fatalf("expected asr_submit/queued, got %q/%q", snap.NextStage(0), snap.Task.Status)
		}
	})

	t.Run("audio_direct reprocesses with latest scheme and rejects running task", func(t *testing.T) {
		v := taskFixture(t, "text")
		// Running/queued task must be rejected.
		if err := v.Reprocess(map[string]Scheme{v.Schemes[0].ID: v.Schemes[0]}, true, false); !errors.Is(err, ErrConflict) {
			t.Fatalf("expected ErrConflict for queued task, got %v", err)
		}
		v.Task.Status = "succeeded"
		v.Task.Results[0].Status = "succeeded"
		v.Task.Results[0].Result = &Result{Summary: "old"}
		latest := v.Schemes[0]
		latest.Version = 5
		latest.Prompt = "new prompt"
		latest.Enabled = true
		if err := v.Reprocess(map[string]Scheme{latest.ID: latest}, true, false); err != nil {
			t.Fatalf("audio_direct Reprocess failed: %v", err)
		}
		if v.NextStage(0) != "analysis" || v.Schemes[0].Prompt != "new prompt" || v.Task.Results[0].Result != nil {
			t.Fatalf("unexpected reprocess state: stage=%q prompt=%q result=%v", v.NextStage(0), v.Schemes[0].Prompt, v.Task.Results[0].Result)
		}
	})
}

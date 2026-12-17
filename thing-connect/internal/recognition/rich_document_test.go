package recognition

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCleanTranscriptForSummary(t *testing.T) {
	s0, s1 := 0, 1
	segs := []TranscriptSegment{
		{Seq: 1, StartMS: 0, EndMS: 2000, SpeakerID: &s0, Content: "7259芯片在门锁成本偏高。"},
		{Seq: 2, StartMS: 2100, EndMS: 2400, SpeakerID: &s1, Content: "嗯。"},
		{Seq: 3, StartMS: 2500, EndMS: 4000, SpeakerID: &s0, Content: "我们优先切入带屏设备。"},
		{Seq: 4, StartMS: 4100, EndMS: 4500, SpeakerID: &s1, Content: "对对对。"},
		{Seq: 5, StartMS: 5000, EndMS: 8000, SpeakerID: &s1, Content: "先在开发板上做视频通话 demo。"},
	}
	got := CleanTranscriptForSummary(segs)
	if strings.Contains(got, "嗯。") || strings.Contains(got, "对对对") {
		t.Fatalf("expected filler utterances stripped, got:\n%s", got)
	}
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 merged speaker turns, got %d:\n%s", len(lines), got)
	}
	if !strings.Contains(lines[0], "说话人1：7259芯片在门锁成本偏高。 我们优先切入带屏设备。") {
		t.Fatalf("unexpected first turn: %s", lines[0])
	}
	if !strings.Contains(lines[1], "[00:05] 说话人2：先在开发板上做视频通话 demo。") {
		t.Fatalf("unexpected second turn: %s", lines[1])
	}

	// Fallback when every utterance is a filler word.
	onlyFillers := CleanTranscriptForSummary([]TranscriptSegment{
		{Seq: 1, StartMS: 0, EndMS: 500, SpeakerID: &s0, Content: "嗯。"},
	})
	if !strings.Contains(onlyFillers, "嗯。") {
		t.Fatalf("expected fallback to keep text when all segments are fillers, got %q", onlyFillers)
	}
}

func TestRichDocumentNormalizeAndPreview(t *testing.T) {
	spec := DefaultRichBriefFormat()
	if err := spec.Validate(); err != nil {
		t.Fatalf("DefaultRichBriefFormat validate failed: %v", err)
	}
	if !spec.IsRichDoc() {
		t.Fatalf("expected rich_doc mode")
	}

	raw := []byte("```json\n" + `{
		"document": {
			"eyebrow": "会谈纪要 · 合作推进",
			"title": "超低成本 AIOS × 探鸽音视频云",
			"subtitle": "共识是先做**视频通话 + AI 对话**两个 demo。",
			"overview": {
				"title": "会谈双方速览",
				"blocks": [
					{"type": "two_col_cards", "columns": [
						{"title": "系统方", "badge": "主推", "items": ["RTOS 微内核超低成本系统"]},
						{"title": "探鸽", "items": ["IoT 音视频云底座"]}
					]}
				]
			},
			"parts": [
				{
					"label": "PART 1",
					"title": "共识与下一步",
					"cards": [
						{
							"title": "架构与成本对比",
							"blocks": [
								{"type": "layer_diagram", "layers": [
									{"title": "探鸽云底座", "highlight": true, "arrow": "标准 API"},
									{"title": "系统内预装应用", "arrow": "应被清空"}
								]},
								{"type": "metric_bars", "bars": [
									{"label": "本系统方案", "value": "约 100 元", "percent": 1.25, "highlight": true},
									{"label": "安卓方案", "value": "约 400-500 元", "percent": 150}
								]},
								{"type": "step_flow", "steps": [{"title": "对接研发", "detail": "拉群明确负责人"}]},
								{"type": "badge_table", "headers": ["品类", "判定"], "rows": [{"cells": ["平板", "主业"], "badge_col": 1, "badge_tone": "invalid"}]},
								{"type": "kv_list", "items": [{"key": "风险", "value": "非洲支付门槛高"}]},
								{"type": "callout", "text": "厂商拿分成大头是预装意愿的关键。"}
							]
						}
					]
				}
			]
		}
	}` + "\n```")

	norm, err := spec.NormalizeResult(raw)
	if err != nil {
		t.Fatalf("NormalizeResult failed: %v", err)
	}
	var doc RichDocument
	if err := json.Unmarshal(norm, &doc); err != nil {
		t.Fatalf("unmarshal normalized rich_doc: %v", err)
	}
	if doc.Title != "超低成本 AIOS × 探鸽音视频云" || len(doc.Parts) != 1 || doc.Overview == nil {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	blocks := doc.Parts[0].Cards[0].Blocks
	if len(blocks) != 6 {
		t.Fatalf("expected 6 blocks, got %d", len(blocks))
	}
	if blocks[0].Layers[1].Arrow != "" {
		t.Fatalf("expected last layer arrow cleared, got %q", blocks[0].Layers[1].Arrow)
	}
	if blocks[1].Bars[1].Percent != 100 {
		t.Fatalf("expected percent clamped to 100, got %d", blocks[1].Bars[1].Percent)
	}
	if blocks[2].Steps[0].Num != "1" {
		t.Fatalf("expected auto step num '1', got %q", blocks[2].Steps[0].Num)
	}
	if blocks[3].Rows[0].BadgeTone != "blue" {
		t.Fatalf("expected invalid tone normalized to blue, got %q", blocks[3].Rows[0].BadgeTone)
	}
	if blocks[5].Label != "提示" {
		t.Fatalf("expected default callout label '提示', got %q", blocks[5].Label)
	}
	preview := spec.ExtractSummaryPreview(norm)
	if !strings.Contains(preview, "超低成本 AIOS × 探鸽音视频云") || strings.Contains(preview, "**") {
		t.Fatalf("unexpected preview: %q", preview)
	}
}

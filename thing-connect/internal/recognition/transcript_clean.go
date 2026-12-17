package recognition

import (
	"fmt"
	"strings"
	"unicode"
)

// fillerUtterances lists pure backchannel/filler utterances that add noise and
// bloat without carrying factual content for LLM summarization.
var fillerUtterances = map[string]bool{
	"嗯": true, "嗯嗯": true, "嗯嗯嗯": true, "嗯嗯嗯嗯": true, "嗯嗯嗯嗯嗯": true, "嗯嗯嗯嗯嗯嗯": true,
	"对": true, "对对": true, "对对对": true, "对对对对": true, "对的": true, "对呀": true, "对吧": true, "对啊": true,
	"是": true, "是的": true, "是是": true, "是是是": true, "是的是的": true, "是的是的是的": true, "是啊": true, "是吧": true,
	"啊": true, "啊啊": true, "啊啊啊": true, "啊对": true, "啊对对": true, "啊对对对": true, "啊是": true,
	"哦": true, "哦哦": true, "噢": true, "呃": true, "额": true, "唉": true, "哎": true,
	"好": true, "好的": true, "好好": true, "行": true, "行行": true, "明白": true, "明白了": true, "理解": true, "理解了": true,
	"哈哈": true, "哈哈哈": true, "哈": true, "呵呵": true,
	"ok": true, "okay": true,
}

func normalizeFillerKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isFillerUtterance(s string) bool {
	key := normalizeFillerKey(s)
	if key == "" {
		return true
	}
	if fillerUtterances[key] {
		return true
	}
	// Collapse repeated single filler runes (e.g. "嗯嗯嗯嗯嗯嗯嗯", "对对对对对").
	runes := []rune(key)
	if len(runes) >= 2 && len(runes) <= 12 {
		allSame := true
		for _, r := range runes[1:] {
			if r != runes[0] {
				allSame = false
				break
			}
		}
		if allSame && fillerUtterances[string(runes[0])] {
			return true
		}
	}
	return false
}

func formatTranscriptClock(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	sec := ms / 1000
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

// CleanTranscriptForSummary strips pure backchannel filler segments, merges
// consecutive turns by the same speaker, and formats a compact dialogue script
// for LLM summarization while leaving persisted raw segments untouched.
func CleanTranscriptForSummary(segments []TranscriptSegment) string {
	if len(segments) == 0 {
		return ""
	}
	speakers := map[int]int{}
	speakerLabel := func(id *int) string {
		if id == nil {
			return "说话人"
		}
		if idx, ok := speakers[*id]; ok {
			return fmt.Sprintf("说话人%d", idx)
		}
		idx := len(speakers) + 1
		speakers[*id] = idx
		return fmt.Sprintf("说话人%d", idx)
	}

	build := func(filterFillers bool) string {
		type turn struct {
			speakerKey int
			hasSpeaker bool
			label      string
			startMS    int64
			parts      []string
			runeCount  int
		}
		var turns []turn
		for _, seg := range segments {
			text := strings.TrimSpace(seg.Content)
			if text == "" {
				continue
			}
			if filterFillers && isFillerUtterance(text) {
				continue
			}
			hasSpk := seg.SpeakerID != nil
			spkKey := -1
			if hasSpk {
				spkKey = *seg.SpeakerID
			}
			label := speakerLabel(seg.SpeakerID)
			textRunes := len([]rune(text))
			if len(turns) > 0 {
				last := &turns[len(turns)-1]
				if last.hasSpeaker == hasSpk && last.speakerKey == spkKey && last.runeCount+textRunes <= 600 {
					last.parts = append(last.parts, text)
					last.runeCount += textRunes
					continue
				}
			}
			turns = append(turns, turn{
				speakerKey: spkKey,
				hasSpeaker: hasSpk,
				label:      label,
				startMS:    seg.StartMS,
				parts:      []string{text},
				runeCount:  textRunes,
			})
		}
		if len(turns) == 0 {
			return ""
		}
		var b strings.Builder
		for i, t := range turns {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteByte('[')
			b.WriteString(formatTranscriptClock(t.startMS))
			b.WriteString("] ")
			b.WriteString(t.label)
			b.WriteString("：")
			b.WriteString(strings.Join(t.parts, " "))
		}
		return b.String()
	}

	if cleaned := build(true); cleaned != "" {
		return cleaned
	}
	return build(false)
}

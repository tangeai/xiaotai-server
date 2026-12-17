package recognition

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const FormatModeRichDoc = "rich_doc"

// RichDocument is a dynamic multi-part visual brief AST modeled after
// high-density executive meeting notes. It supports adaptive chapters (PART 1..N)
// and 8 declarative visual block types rendered consistently across Mini Program,
// H5, Markdown, plain text, and PDF exports.
type RichDocument struct {
	Eyebrow  string     `json:"eyebrow"`
	Title    string     `json:"title"`
	Subtitle string     `json:"subtitle"`
	Overview *RichCard  `json:"overview,omitempty"`
	Parts    []RichPart `json:"parts"`
}

type RichPart struct {
	Label    string     `json:"label"`
	Title    string     `json:"title"`
	Subtitle string     `json:"subtitle,omitempty"`
	Cards    []RichCard `json:"cards"`
}

type RichCard struct {
	Title  string      `json:"title,omitempty"`
	Intro  string      `json:"intro,omitempty"`
	Blocks []RichBlock `json:"blocks"`
	Footer string      `json:"footer,omitempty"`
}

type RichBlock struct {
	Type    string           `json:"type"`
	Text    string           `json:"text,omitempty"`
	Label   string           `json:"label,omitempty"`
	Note    string           `json:"note,omitempty"`
	Columns []RichColumnCard `json:"columns,omitempty"`
	Layers  []RichLayer      `json:"layers,omitempty"`
	Steps   []RichStep       `json:"steps,omitempty"`
	Bars    []RichMetricBar  `json:"bars,omitempty"`
	Headers []string         `json:"headers,omitempty"`
	Rows    []RichTableRow   `json:"rows,omitempty"`
	Items   []RichKVItem     `json:"items,omitempty"`
}

type RichColumnCard struct {
	Title    string   `json:"title"`
	Badge    string   `json:"badge,omitempty"`
	Subtitle string   `json:"subtitle,omitempty"`
	Items    []string `json:"items"`
}

type RichLayer struct {
	Title     string `json:"title"`
	Detail    string `json:"detail,omitempty"`
	Highlight bool   `json:"highlight,omitempty"`
	Arrow     string `json:"arrow,omitempty"`
}

type RichStep struct {
	Num    string `json:"num,omitempty"`
	Title  string `json:"title"`
	Badge  string `json:"badge,omitempty"`
	Detail string `json:"detail"`
}

// flexInt tolerates integer, floating-point (e.g. 1.25 from 100KB/8MB), and
// numeric/percentage string values returned by LLMs while always marshaling as
// a canonical JSON int.
type flexInt int

func (fi *flexInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*fi = 0
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var str string
		if err := json.Unmarshal(data, &str); err != nil {
			return err
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(str), "%"))
		if s == "" {
			*fi = 0
			return nil
		}
	}
	if i, err := strconv.Atoi(s); err == nil {
		*fi = flexInt(i)
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("invalid numeric value %q", s)
	}
	*fi = flexInt(math.Round(f))
	return nil
}

type RichMetricBar struct {
	Label     string  `json:"label"`
	Value     string  `json:"value"`
	Percent   flexInt `json:"percent"`
	Highlight bool    `json:"highlight,omitempty"`
}

type RichTableRow struct {
	Cells     []string `json:"cells"`
	BadgeCol  flexInt  `json:"badge_col,omitempty"`
	BadgeTone string   `json:"badge_tone,omitempty"`
}

type RichKVItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func RichDocPromptInstructions() string {
	return `输出 JSON 顶层必须是一个对象，包含以下英文键名（严禁套外层包装键，严禁使用 null，正文与表格中禁止使用 Emoji 表情符号）：
- eyebrow（字符串）：简短分类眉标，如 "会谈纪要 · 合作推进" 或 "项目评审 · 架构决策"。
- title（字符串）：1 句精炼有力的核心大标题（10～26 字），概括整场录音的最高层主题，不要只抓开头某一句细节。
- subtitle（字符串）：2～3 句高层导语，讲清背景、核心共识与结论，可用 **双星号** 标出 2～4 个最关键短语。
- overview（可选卡片对象，长会谈推荐提供）：如 "会谈双方速览" 或 "核心结论总览"，结构同下方 card。
- parts（数组，1～4 个章节）：按录音信息密度自适应拆章（短语音 1 章，长会谈 2～4 章）。每个 part 包含：
  - label：如 "PART 1"、"PART 2"
  - title：章节标题（优先把「共识与下一步 / 核心结论与行动」放在 PART 1）
  - subtitle：1 句章节导语
  - cards（数组，每章 1～5 张卡片）：每张 card 包含 title（卡片标题）、intro（可选导语，支持 **双星号**）、blocks（视觉块数组，至少 1 个）、footer（可选底部补充结论）。

blocks 中每个元素通过 "type" 从以下 8 种视觉组件中按语义自由选用，让排版丰富清晰：
1. {"type":"two_col_cards","columns":[{"title":"","badge":"","subtitle":"","items":["要点1","要点2"]}]}
   适用：双方速览、两个方案/应用对比、两种计费/模式对比（固定 2 栏效果最佳）。
2. {"type":"layer_diagram","layers":[{"title":"","detail":"","highlight":false,"arrow":"下一步/连接标注"}],"note":""}
   适用：技术架构、调用链路、商业分层、因果演进（highlight:true 高亮关键层，末层 arrow 留空）。
3. {"type":"step_flow","steps":[{"num":"1","title":"","badge":"","detail":""}]}
   适用：推进节奏、里程碑、时间线、落地步骤。
4. {"type":"metric_bars","bars":[{"label":"","value":"约 100 元","percent":25,"highlight":true}],"note":""}
   适用：成本对比、体积压缩对比、份额/耗时对比（percent 为 0～100 整数，用于画横向比例条）。
5. {"type":"badge_table","headers":["列1","列2","列3"],"rows":[{"cells":["值1","值2","值3"],"badge_col":1,"badge_tone":"blue"}]}
   适用：品类判定表、竞品对比表、待办矩阵（badge_col 为需要高亮徽章的列索引，badge_tone 可选 "blue"|"green"|"amber"|"gray"，无徽章时不填或置 -1）。
6. {"type":"kv_list","items":[{"key":"小标题","value":"精炼说明（可用 **双星号**）"}]}
   适用：风险与待确认、收费细则、关键要点条列。
7. {"type":"callout","label":"提示","text":"高一层洞察、关键提醒或决策前提"}
   适用：核心洞察、关键商业逻辑、风险提醒。
8. {"type":"paragraph","text":"精炼说明段落（可用 **双星号**）"}
   适用：承上启下的文字说明。`
}

func RichDocExampleJSON() string {
	return `{"eyebrow":"会谈纪要 · 合作推进","title":"主题大标题","subtitle":"2-3句概括核心共识与结论，可用**双星号**强调关键点。","overview":{"title":"会谈双方速览","blocks":[{"type":"two_col_cards","columns":[{"title":"甲方","badge":"","subtitle":"","items":["核心定位与优势"]},{"title":"乙方","badge":"","subtitle":"","items":["核心能力与资源"]}]}]},"parts":[{"label":"PART 1","title":"共识与下一步","subtitle":"当场敲定的切入方向与推进节奏。","cards":[{"title":"推进节奏与分工","intro":"","blocks":[{"type":"step_flow","steps":[{"num":"1","title":"对接研发","badge":"优先","detail":"拉群明确负责人并约定联调时间"}]}],"footer":""}]}]}`
}

func cleanRichText(s string, maxBytes int) string {
	cleaned, ok := sanitizeStructuredString(s)
	if !ok {
		return ""
	}
	if maxBytes > 0 && len(cleaned) > maxBytes {
		cleaned = truncateRunes(cleaned, maxBytes/3)
	}
	return cleaned
}

func normalizeBadgeTone(tone string) string {
	switch strings.ToLower(strings.TrimSpace(tone)) {
	case "blue", "green", "amber", "gray":
		return strings.ToLower(strings.TrimSpace(tone))
	default:
		return "blue"
	}
}

func normalizeRichBlock(b RichBlock) (RichBlock, bool) {
	b.Type = strings.ToLower(strings.TrimSpace(b.Type))
	b.Text = cleanRichText(b.Text, 4096)
	b.Label = cleanRichText(b.Label, 128)
	b.Note = cleanRichText(b.Note, 1024)

	switch b.Type {
	case "paragraph":
		if b.Text == "" {
			return RichBlock{}, false
		}
		return RichBlock{Type: "paragraph", Text: b.Text}, true

	case "callout":
		if b.Text == "" {
			return RichBlock{}, false
		}
		if b.Label == "" {
			b.Label = "提示"
		}
		return RichBlock{Type: "callout", Label: b.Label, Text: b.Text}, true

	case "two_col_cards":
		cols := make([]RichColumnCard, 0, len(b.Columns))
		for _, col := range b.Columns {
			if len(cols) >= 4 {
				break
			}
			c := RichColumnCard{
				Title:    cleanRichText(col.Title, 256),
				Badge:    cleanRichText(col.Badge, 64),
				Subtitle: cleanRichText(col.Subtitle, 256),
			}
			for _, it := range col.Items {
				if len(c.Items) >= 12 {
					break
				}
				if s := cleanRichText(it, 1024); s != "" {
					c.Items = append(c.Items, s)
				}
			}
			if c.Title != "" || len(c.Items) > 0 {
				cols = append(cols, c)
			}
		}
		if len(cols) == 0 {
			return RichBlock{}, false
		}
		return RichBlock{Type: "two_col_cards", Columns: cols}, true

	case "layer_diagram":
		layers := make([]RichLayer, 0, len(b.Layers))
		for _, l := range b.Layers {
			if len(layers) >= 10 {
				break
			}
			title := cleanRichText(l.Title, 256)
			detail := cleanRichText(l.Detail, 512)
			if title == "" && detail == "" {
				continue
			}
			layers = append(layers, RichLayer{
				Title:     title,
				Detail:    detail,
				Highlight: l.Highlight,
				Arrow:     cleanRichText(l.Arrow, 128),
			})
		}
		if len(layers) == 0 {
			return RichBlock{}, false
		}
		layers[len(layers)-1].Arrow = ""
		return RichBlock{Type: "layer_diagram", Layers: layers, Note: b.Note}, true

	case "step_flow":
		steps := make([]RichStep, 0, len(b.Steps))
		for i, st := range b.Steps {
			if len(steps) >= 12 {
				break
			}
			title := cleanRichText(st.Title, 256)
			detail := cleanRichText(st.Detail, 1024)
			if title == "" && detail == "" {
				continue
			}
			num := cleanRichText(st.Num, 16)
			if num == "" {
				num = fmt.Sprintf("%d", i+1)
			}
			steps = append(steps, RichStep{
				Num:    num,
				Title:  title,
				Badge:  cleanRichText(st.Badge, 64),
				Detail: detail,
			})
		}
		if len(steps) == 0 {
			return RichBlock{}, false
		}
		return RichBlock{Type: "step_flow", Steps: steps}, true

	case "metric_bars":
		bars := make([]RichMetricBar, 0, len(b.Bars))
		for _, bar := range b.Bars {
			if len(bars) >= 8 {
				break
			}
			label := cleanRichText(bar.Label, 128)
			val := cleanRichText(bar.Value, 128)
			if label == "" && val == "" {
				continue
			}
			pct := int(bar.Percent)
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			bars = append(bars, RichMetricBar{
				Label:     label,
				Value:     val,
				Percent:   flexInt(pct),
				Highlight: bar.Highlight,
			})
		}
		if len(bars) == 0 {
			return RichBlock{}, false
		}
		return RichBlock{Type: "metric_bars", Bars: bars, Note: b.Note}, true

	case "badge_table":
		headers := make([]string, 0, len(b.Headers))
		for _, h := range b.Headers {
			if len(headers) >= 8 {
				break
			}
			headers = append(headers, cleanRichText(h, 128))
		}
		rows := make([]RichTableRow, 0, len(b.Rows))
		for _, row := range b.Rows {
			if len(rows) >= 24 {
				break
			}
			cells := make([]string, 0, len(row.Cells))
			nonEmpty := false
			for _, c := range row.Cells {
				if len(cells) >= 8 {
					break
				}
				s := cleanRichText(c, 512)
				if s != "" {
					nonEmpty = true
				}
				cells = append(cells, s)
			}
			if !nonEmpty {
				continue
			}
			bc := int(row.BadgeCol)
			if bc < 0 || bc >= len(cells) {
				bc = -1
			}
			tone := ""
			if bc >= 0 {
				tone = normalizeBadgeTone(row.BadgeTone)
			}
			rows = append(rows, RichTableRow{
				Cells:     cells,
				BadgeCol:  flexInt(bc),
				BadgeTone: tone,
			})
		}
		if len(rows) == 0 {
			return RichBlock{}, false
		}
		return RichBlock{Type: "badge_table", Headers: headers, Rows: rows}, true

	case "kv_list":
		items := make([]RichKVItem, 0, len(b.Items))
		for _, it := range b.Items {
			if len(items) >= 20 {
				break
			}
			k := cleanRichText(it.Key, 256)
			v := cleanRichText(it.Value, 2048)
			if k == "" && v == "" {
				continue
			}
			items = append(items, RichKVItem{Key: k, Value: v})
		}
		if len(items) == 0 {
			return RichBlock{}, false
		}
		return RichBlock{Type: "kv_list", Items: items}, true

	default:
		// Graceful fallback: if an unknown block still carries text, render as paragraph.
		if b.Text != "" {
			return RichBlock{Type: "paragraph", Text: b.Text}, true
		}
		return RichBlock{}, false
	}
}

func normalizeRichCard(c RichCard) (RichCard, bool) {
	out := RichCard{
		Title:  cleanRichText(c.Title, 256),
		Intro:  cleanRichText(c.Intro, 2048),
		Footer: cleanRichText(c.Footer, 1024),
	}
	for _, b := range c.Blocks {
		if len(out.Blocks) >= 16 {
			break
		}
		if nb, ok := normalizeRichBlock(b); ok {
			out.Blocks = append(out.Blocks, nb)
		}
	}
	if out.Title == "" && out.Intro == "" && len(out.Blocks) == 0 {
		return RichCard{}, false
	}
	if out.Blocks == nil {
		out.Blocks = []RichBlock{}
	}
	return out, true
}

// NormalizeRichDocument validates and normalizes an LLM JSON payload into a
// canonical RichDocument JSON object.
func NormalizeRichDocument(raw []byte) (json.RawMessage, error) {
	cleaned := stripJSONCodeFence(raw)
	if len(cleaned) == 0 || len(cleaned) > 131072 {
		return nil, fmt.Errorf("%w: rich_doc response empty or exceeds 128KiB", ErrInvalid)
	}
	if !uniqueJSON(cleaned) {
		return nil, fmt.Errorf("%w: rich_doc duplicate json keys or malformed syntax", ErrInvalid)
	}
	// Unwrap single outer wrapper object if the model wrapped the document.
	var outer map[string]json.RawMessage
	if err := json.Unmarshal(cleaned, &outer); err != nil || outer == nil {
		return nil, fmt.Errorf("%w: rich_doc response is not a json object", ErrInvalid)
	}
	if len(outer) == 1 {
		if _, hasTitle := outer["title"]; !hasTitle {
			if _, hasParts := outer["parts"]; !hasParts {
				for _, inner := range outer {
					var innerObj map[string]json.RawMessage
					if json.Unmarshal(inner, &innerObj) == nil && innerObj != nil {
						if _, ok := innerObj["title"]; ok {
							cleaned = inner
						} else if _, ok := innerObj["parts"]; ok {
							cleaned = inner
						}
					}
				}
			}
		}
	}

	var doc RichDocument
	if err := json.Unmarshal(cleaned, &doc); err != nil {
		return nil, fmt.Errorf("%w: rich_doc unmarshal failed: %v", ErrInvalid, err)
	}

	out := RichDocument{
		Eyebrow:  cleanRichText(doc.Eyebrow, 128),
		Title:    cleanRichText(doc.Title, 256),
		Subtitle: cleanRichText(doc.Subtitle, 2048),
		Parts:    make([]RichPart, 0, len(doc.Parts)),
	}
	if doc.Overview != nil {
		if ov, ok := normalizeRichCard(*doc.Overview); ok {
			out.Overview = &ov
		}
	}
	for i, part := range doc.Parts {
		if len(out.Parts) >= 6 {
			break
		}
		np := RichPart{
			Label:    cleanRichText(part.Label, 64),
			Title:    cleanRichText(part.Title, 256),
			Subtitle: cleanRichText(part.Subtitle, 512),
			Cards:    make([]RichCard, 0, len(part.Cards)),
		}
		if np.Label == "" {
			np.Label = fmt.Sprintf("PART %d", i+1)
		}
		for _, card := range part.Cards {
			if len(np.Cards) >= 8 {
				break
			}
			if nc, ok := normalizeRichCard(card); ok {
				np.Cards = append(np.Cards, nc)
			}
		}
		if len(np.Cards) > 0 {
			out.Parts = append(out.Parts, np)
		}
	}
	if out.Title == "" && len(out.Parts) == 0 && out.Overview == nil {
		return nil, fmt.Errorf("%w: rich_doc has neither title nor content", ErrInvalid)
	}
	encoded, err := json.Marshal(out)
	if err != nil || len(encoded) > 131072 {
		return nil, fmt.Errorf("%w: rich_doc marshal failed or too large", ErrInvalid)
	}
	return json.RawMessage(encoded), nil
}

func ExtractRichDocPreview(raw []byte) string {
	var doc RichDocument
	if json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	title := strings.ReplaceAll(strings.TrimSpace(doc.Title), "**", "")
	sub := strings.ReplaceAll(strings.TrimSpace(doc.Subtitle), "**", "")
	switch {
	case title != "" && sub != "":
		return truncateRunes(title+"："+strings.Join(strings.Fields(sub), " "), 200)
	case title != "":
		return truncateRunes(title, 200)
	case sub != "":
		return truncateRunes(strings.Join(strings.Fields(sub), " "), 200)
	default:
		return ""
	}
}

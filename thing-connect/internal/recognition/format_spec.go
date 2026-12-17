package recognition

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MeetingFormat   = `{"title":"会议纪要","fields":[{"key":"brief","label":"摘要","type":"text"},{"key":"decisions","label":"结论","type":"list"},{"key":"todos","label":"待办","type":"table","columns":[{"key":"task","label":"事项"},{"key":"owner","label":"负责人"},{"key":"due","label":"截止时间"}]}]}`
	MeetingPrompt   = "按会议纪要整理已明确的要点、结论和行动项，保留原意。负责人和截止时间未提及时留空，不推测。"
	RichBriefFormat = `{"title":"AI 深度纪要","mode":"rich_doc","fields":[]}`
	RichBriefPrompt = "你是一位顶级咨询顾问兼深度编辑。请将录音对话整理为高信息密度、结构清晰、可视化呈现的「AI 深度纪要」。\n核心原则：\n1. 严格忠于录音事实，绝不编造未提及的数据、人名或结论；保留所有关键数字（价格、成本、时长、容量、比例、日期、出货量等）。\n2. 角色与术语纠偏：根据上下文推断说话人身份（如“系统方”“探鸽方”“产品负责人”），严禁输出 speaker_id:0 等内部编号；对 ASR 同音错字（如品牌名、芯片型号、技术缩写）结合上下文统一纠正。\n3. 倒金字塔结构：首页给出直击核心的大标题、2～3 句高层导语和「速览卡片」（如会谈双方速览/核心结论）；PART 1 优先呈现「共识与下一步 / 核心结论与行动」，后续 PART 按主题逻辑展开（短语音 1 个 PART 即可，长会谈自动拆为 2～4 个 PART）。\n4. 善用可视化组件：双方/方案对比优先用 two_col_cards，架构/流程/调用链用 layer_diagram，时间节奏/落地步骤用 step_flow，成本/体积/份额对比用 metric_bars，品类/竞品判定矩阵用 badge_table，风险/细则用 kv_list，高一层商业或技术洞察用 callout。"
)

// Column describes one key/label pair in a FormatSpec field or table column.
type Column struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Field describes one structured output section (text, list, or table).
// Display is an optional presentation hint (headline, lead, tags, timeline,
// flow, cards, callout) rendered by visual clients while preserving backward
// compatibility with plain text/list/table consumers.
type Field struct {
	Column
	Type    string   `json:"type"`
	Display string   `json:"display,omitempty"`
	Columns []Column `json:"columns,omitempty"`
}

// FormatSpec defines a declarative structured output schema validated strictly
// against LLM responses and rendered consistently in UI and PDF/Markdown exports.
// Mode "" uses fixed Fields; Mode "rich_doc" uses the dynamic RichDocument AST.
type FormatSpec struct {
	Title  string  `json:"title"`
	Mode   string  `json:"mode,omitempty"`
	Fields []Field `json:"fields"`
}

func (f FormatSpec) IsRichDoc() bool {
	return f.Mode == FormatModeRichDoc
}

var (
	formatFieldKey = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,31}$`)
	qwenModelName  = regexp.MustCompile(`^qwen[a-zA-Z0-9._-]{1,60}$`)
)

func DefaultMeetingFormat() FormatSpec {
	var spec FormatSpec
	_ = json.Unmarshal([]byte(MeetingFormat), &spec)
	return spec
}

func DefaultRichBriefFormat() FormatSpec {
	var spec FormatSpec
	_ = json.Unmarshal([]byte(RichBriefFormat), &spec)
	return spec
}

func validFieldDisplay(fieldType, display string) bool {
	if display == "" {
		return true
	}
	switch fieldType {
	case "text":
		return display == "headline" || display == "lead" || display == "callout"
	case "list":
		return display == "tags" || display == "cards"
	case "table":
		return display == "tags" || display == "timeline" || display == "flow" || display == "cards"
	default:
		return false
	}
}

func validFormatLabel(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 40 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (c Column) valid(seen map[string]bool) bool {
	if seen[c.Key] || !formatFieldKey.MatchString(c.Key) || !validFormatLabel(c.Label) ||
		c.Key == "constructor" || c.Key == "prototype" || c.Key == "__proto__" {
		return false
	}
	seen[c.Key] = true
	return true
}

// uniqueJSON rejects duplicate properties at every depth before encoding/json
// can coalesce them.
func uniqueJSON(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	var read func(int) bool
	read = func(depth int) bool {
		if depth > 16 {
			return false
		}
		tok, err := d.Token()
		if err != nil {
			return false
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return true
		}
		seen := map[string]bool{}
		for d.More() {
			if delim == '{' {
				k, e := d.Token()
				name, ok := k.(string)
				if e != nil || !ok || seen[name] {
					return false
				}
				seen[name] = true
			}
			if !read(depth + 1) {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	if !read(0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

// Validate checks FormatSpec structural constraints and encoded byte size.
func (f FormatSpec) Validate() error {
	raw, err := json.Marshal(f)
	if err != nil || len(raw) > 8192 || !uniqueJSON(raw) {
		return ErrInvalid
	}
	if !validFormatLabel(f.Title) {
		return ErrInvalid
	}
	if f.Mode != "" && f.Mode != FormatModeRichDoc {
		return ErrInvalid
	}
	if f.IsRichDoc() {
		return nil
	}
	if len(f.Fields) < 1 || len(f.Fields) > 12 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, v := range f.Fields {
		if !v.valid(seen) || !validFieldDisplay(v.Type, v.Display) {
			return ErrInvalid
		}
		switch v.Type {
		case "text", "list":
			if len(v.Columns) != 0 {
				return ErrInvalid
			}
		case "table":
			if len(v.Columns) < 1 || len(v.Columns) > 8 {
				return ErrInvalid
			}
			cols := map[string]bool{}
			for _, col := range v.Columns {
				if !col.valid(cols) {
					return ErrInvalid
				}
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}

// ParseFormatSpec strictly parses raw JSON into a validated FormatSpec.
func ParseFormatSpec(raw []byte) (FormatSpec, error) {
	var spec FormatSpec
	if len(raw) > 8192 || !uniqueJSON(raw) {
		return spec, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&spec) != nil || dec.Decode(new(any)) != io.EOF {
		return spec, ErrInvalid
	}
	return spec, spec.Validate()
}

func validStructuredString(v any) bool {
	s, ok := v.(string)
	return ok && len(s) <= 8192 && strings.IndexFunc(s, func(c rune) bool { return unicode.IsControl(c) && c != '\n' && c != '\t' }) < 0
}

// ValidateResult strictly validates an LLM JSON object against f.
func (f FormatSpec) ValidateResult(raw []byte) error {
	if f.IsRichDoc() {
		_, err := NormalizeRichDocument(raw)
		return err
	}
	var obj map[string]any
	if len(raw) > 32768 || !uniqueJSON(raw) || json.Unmarshal(raw, &obj) != nil || len(obj) != len(f.Fields) {
		return ErrInvalid
	}
	for _, field := range f.Fields {
		v, exists := obj[field.Key]
		if !exists {
			return ErrInvalid
		}
		if field.Type == "text" {
			if !validStructuredString(v) {
				return ErrInvalid
			}
			continue
		}
		items, ok := v.([]any)
		if !ok || len(items) > 100 {
			return ErrInvalid
		}
		for _, item := range items {
			if field.Type == "list" {
				if !validStructuredString(item) {
					return ErrInvalid
				}
				continue
			}
			row, ok := item.(map[string]any)
			if !ok || len(row) != len(field.Columns) {
				return ErrInvalid
			}
			for _, col := range field.Columns {
				if !validStructuredString(row[col.Key]) {
					return ErrInvalid
				}
			}
		}
	}
	return nil
}

// ExampleJSON builds a minimal JSON skeleton matching f to guide LLM output.
func (f FormatSpec) ExampleJSON() string {
	if f.IsRichDoc() {
		return RichDocExampleJSON()
	}
	out := make(map[string]any, len(f.Fields))
	for _, field := range f.Fields {
		switch field.Type {
		case "text":
			out[field.Key] = ""
		case "list":
			out[field.Key] = []string{}
		case "table":
			row := make(map[string]string, len(field.Columns))
			for _, col := range field.Columns {
				row[col.Key] = ""
			}
			out[field.Key] = []map[string]string{row}
		}
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

// PromptInstructions renders an unambiguous plain-text field specification for
// LLM system prompts without leaking the outer FormatSpec wrapper keys
// ("title"/"fields") that models frequently copy verbatim.
func (f FormatSpec) PromptInstructions() string {
	if f.IsRichDoc() {
		return RichDocPromptInstructions()
	}
	var b strings.Builder
	b.WriteString("输出 JSON 顶层必须且只能包含以下英文键名（严禁使用中文标签作为键名，严禁在最外层再套一层包装键）：\n")
	for _, field := range f.Fields {
		switch field.Type {
		case "text":
			fmt.Fprintf(&b, "- %q（%s）：字符串，未知填 \"\"\n", field.Key, field.Label)
		case "list":
			fmt.Fprintf(&b, "- %q（%s）：字符串数组，无内容填 []\n", field.Key, field.Label)
		case "table":
			cols := make([]string, 0, len(field.Columns))
			for _, col := range field.Columns {
				cols = append(cols, fmt.Sprintf("%q（%s）", col.Key, col.Label))
			}
			fmt.Fprintf(&b, "- %q（%s）：对象数组，每个对象包含英文键 %s，值均为字符串，未知填 \"\"，无内容填 []\n",
				field.Key, field.Label, strings.Join(cols, "、"))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (f FormatSpec) matchesAnyKey(obj map[string]any) bool {
	for _, field := range f.Fields {
		if _, ok := obj[field.Key]; ok {
			return true
		}
		if field.Label != "" {
			if _, ok := obj[field.Label]; ok {
				return true
			}
		}
	}
	return false
}

func summarizeObjectKeys(obj map[string]any) string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, truncateRunes(k, 32))
	}
	sort.Strings(keys)
	if len(keys) > 10 {
		keys = append(keys[:10], "...")
	}
	return strings.Join(keys, ",")
}

func stripJSONCodeFence(raw []byte) []byte {
	b := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(b, []byte("```")) {
		return b
	}
	nl := bytes.IndexByte(b, '\n')
	if nl < 0 {
		return b
	}
	b = bytes.TrimSpace(b[nl+1:])
	if bytes.HasSuffix(b, []byte("```")) {
		b = bytes.TrimSuffix(b, []byte("```"))
	}
	return bytes.TrimSpace(b)
}

func sanitizeStructuredString(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		s := strings.ReplaceAll(x, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		if len(s) > 8192 || strings.IndexFunc(s, func(c rune) bool { return unicode.IsControl(c) && c != '\n' && c != '\t' }) >= 0 {
			return "", false
		}
		return s, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	default:
		return "", false
	}
}

// NormalizeResult tolerates harmless LLM formatting drift (markdown code fences,
// CRLF newlines, null/missing optional fields, scalar numbers/booleans, and extra
// unknown keys) while enforcing strict FormatSpec compliance on the returned JSON.
func (f FormatSpec) NormalizeResult(raw []byte) (json.RawMessage, error) {
	if f.IsRichDoc() {
		return NormalizeRichDocument(raw)
	}
	cleaned := stripJSONCodeFence(raw)
	if len(cleaned) == 0 || len(cleaned) > 32768 {
		return nil, fmt.Errorf("%w: response length out of bounds (%d)", ErrInvalid, len(cleaned))
	}
	if !uniqueJSON(cleaned) {
		return nil, fmt.Errorf("%w: duplicate json keys or malformed syntax", ErrInvalid)
	}
	var obj map[string]any
	if err := json.Unmarshal(cleaned, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("%w: response is not a json object", ErrInvalid)
	}
	// Unwrap a single outer wrapper object (e.g. {"会议纪要": {...}} or {"result": {...}})
	// when the outer level does not match any schema field directly.
	if !f.matchesAnyKey(obj) && len(obj) == 1 {
		for _, onlyVal := range obj {
			if inner, ok := onlyVal.(map[string]any); ok && f.matchesAnyKey(inner) {
				obj = inner
			}
		}
	}

	out := make(map[string]any, len(f.Fields))
	matched := 0
	for _, field := range f.Fields {
		v, exists := obj[field.Key]
		if !exists && field.Label != "" {
			v, exists = obj[field.Label]
		}
		if exists {
			matched++
		}
		switch field.Type {
		case "text":
			s, ok := sanitizeStructuredString(v)
			if !ok {
				return nil, fmt.Errorf("%w: field %q expected string", ErrInvalid, field.Key)
			}
			out[field.Key] = s
		case "list":
			if !exists || v == nil {
				out[field.Key] = []string{}
				continue
			}
			if s, ok := v.(string); ok {
				cleanText, valid := sanitizeStructuredString(s)
				if !valid {
					return nil, fmt.Errorf("%w: field %q expected array", ErrInvalid, field.Key)
				}
				var lines []string
				for _, line := range strings.Split(cleanText, "\n") {
					if trimmed := strings.TrimSpace(line); trimmed != "" {
						lines = append(lines, trimmed)
					}
				}
				if len(lines) > 100 {
					return nil, fmt.Errorf("%w: field %q expected array", ErrInvalid, field.Key)
				}
				if lines == nil {
					lines = []string{}
				}
				out[field.Key] = lines
				continue
			}
			items, ok := v.([]any)
			if !ok || len(items) > 100 {
				return nil, fmt.Errorf("%w: field %q expected array", ErrInvalid, field.Key)
			}
			cleanItems := make([]string, 0, len(items))
			for _, item := range items {
				if item == nil {
					continue
				}
				s, ok := sanitizeStructuredString(item)
				if !ok {
					return nil, fmt.Errorf("%w: field %q item expected string", ErrInvalid, field.Key)
				}
				cleanItems = append(cleanItems, s)
			}
			out[field.Key] = cleanItems
		case "table":
			if !exists || v == nil {
				out[field.Key] = []map[string]string{}
				continue
			}
			if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
				out[field.Key] = []map[string]string{}
				continue
			}
			items, ok := v.([]any)
			if !ok || len(items) > 100 {
				return nil, fmt.Errorf("%w: field %q expected table array", ErrInvalid, field.Key)
			}
			cleanRows := make([]map[string]string, 0, len(items))
			for _, item := range items {
				if item == nil {
					continue
				}
				row, ok := item.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("%w: field %q row expected object", ErrInvalid, field.Key)
				}
				cleanRow := make(map[string]string, len(field.Columns))
				for _, col := range field.Columns {
					colVal, colExists := row[col.Key]
					if !colExists && col.Label != "" {
						colVal = row[col.Label]
					}
					s, ok := sanitizeStructuredString(colVal)
					if !ok {
						return nil, fmt.Errorf("%w: field %q column %q expected string", ErrInvalid, field.Key, col.Key)
					}
					cleanRow[col.Key] = s
				}
				cleanRows = append(cleanRows, cleanRow)
			}
			out[field.Key] = cleanRows
		default:
			return nil, fmt.Errorf("%w: unsupported field type %q", ErrInvalid, field.Type)
		}
	}
	if len(f.Fields) > 0 && matched == 0 {
		return nil, fmt.Errorf("%w: no schema fields matched (got_keys=[%s])", ErrInvalid, summarizeObjectKeys(obj))
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal normalized result", ErrInvalid)
	}
	if err := f.ValidateResult(encoded); err != nil {
		return nil, fmt.Errorf("%w: post-normalize validation failed", ErrInvalid)
	}
	return json.RawMessage(encoded), nil
}

// ExtractSummaryPreview extracts a concise one-line preview from a validated
// structured result for display in unified recognition record lists.
func (f FormatSpec) ExtractSummaryPreview(raw []byte) string {
	if f.IsRichDoc() {
		return ExtractRichDocPreview(raw)
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	for _, field := range f.Fields {
		v, ok := obj[field.Key]
		if !ok {
			continue
		}
		switch field.Type {
		case "text":
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				clean := strings.ReplaceAll(s, "**", "")
				return truncateRunes(strings.Join(strings.Fields(clean), " "), 200)
			}
		case "list":
			if items, ok := v.([]any); ok && len(items) > 0 {
				var parts []string
				for _, item := range items {
					if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
						parts = append(parts, strings.TrimSpace(s))
					}
					if len(parts) >= 2 {
						break
					}
				}
				if len(parts) > 0 {
					return truncateRunes(strings.Join(parts, "；"), 200)
				}
			}
		}
	}
	return ""
}

func truncateRunes(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit])
}

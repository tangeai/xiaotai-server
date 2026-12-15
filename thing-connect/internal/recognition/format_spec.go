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
	RichBriefFormat = `{"title":"AI 深度纪要","fields":[{"key":"headline","label":"核心标题","type":"text","display":"headline"},{"key":"summary","label":"事件导语","type":"text","display":"lead"},{"key":"meta","label":"关键信息","type":"table","display":"tags","columns":[{"key":"label","label":"维度"},{"key":"value","label":"内容"}]},{"key":"timeline","label":"事件链条","type":"table","display":"timeline","columns":[{"key":"stage","label":"阶段"},{"key":"title","label":"节点"},{"key":"badge","label":"标签"},{"key":"detail","label":"说明"}]},{"key":"flow","label":"机制示意","type":"table","display":"flow","columns":[{"key":"node","label":"环节"},{"key":"sub","label":"补充"},{"key":"arrow","label":"流向"}]},{"key":"measures","label":"核心方案与措施","type":"table","display":"cards","columns":[{"key":"title","label":"措施"},{"key":"detail","label":"具体内容"},{"key":"owner","label":"责任方/状态"}]},{"key":"insight","label":"要点提示","type":"text","display":"callout"}]}`
	RichBriefPrompt = "请作为专业深度编辑，将这段录音逐字稿整理成类似“可视化深度简报”的结构化纪要。去除口语赘词与重复，严格忠于原意，绝不编造未提及的事实：\n1. headline（核心标题）：用 1 句 15～25 字的新闻式标题点明核心事件与动作。\n2. summary（事件导语）：用 2～3 句精炼概括背景、原因和应对动作，可用 **双星号** 标出 2～4 个最关键的事实短语。\n3. meta（关键信息）：提炼 2～5 个关键元信息维度（如“会议”“提案方”“问题来源”“涉及对象”等），录音中明确提及的才写。\n4. timeline（事件链条）：按事实发生或陈述的因果脉络梳理节点，stage 用简短阶段词（如“起因”“后果”“发现”“核实”“应对”），title 为 6～12 字节点标题，badge 为可选状态徽章（如“问题根源”“进行中”，无则留空 \"\"），detail 为精炼说明。\n5. flow（机制示意）：如果录音存在清晰因果链或流程（2～4 个环节），按顺序填入 node（环节短词）、sub（简短补充，无则留空）、arrow（指向下一环节的连接词，末节点留空）；若无明显因果流程则返回空数组 []。\n6. measures（核心方案与措施）：按陈述顺序提炼提出的具体方案、措施或待办；title 为措施标题，detail 写清出发点与具体做法（可用 **双星号** 标出核心短语），owner 写责任方或状态，未提及留空 \"\"。\n7. insight（要点提示）：用 2～3 句高一层提炼核心逻辑路径（如“止损 → 公开认错 → 长期承诺”），客观指出哪些是可立即执行的具体动作、哪些仍为方向性表述待明确。"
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
type FormatSpec struct {
	Title  string  `json:"title"`
	Fields []Field `json:"fields"`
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
		if depth > 8 {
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
	if !validFormatLabel(f.Title) || len(f.Fields) < 1 || len(f.Fields) > 12 {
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

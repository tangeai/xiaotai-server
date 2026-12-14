package recognition

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MeetingFormat = `{"title":"会议纪要","fields":[{"key":"brief","label":"摘要","type":"text"},{"key":"decisions","label":"结论","type":"list"},{"key":"todos","label":"待办","type":"table","columns":[{"key":"task","label":"事项"},{"key":"owner","label":"负责人"},{"key":"due","label":"截止时间"}]}]}`
	MeetingPrompt = "按会议纪要整理已明确的要点、结论和行动项，保留原意。负责人和截止时间未提及时留空，不推测。"
)

// Column describes one key/label pair in a FormatSpec field or table column.
type Column struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Field describes one structured output section (text, list, or table).
type Field struct {
	Column
	Type    string   `json:"type"`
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
		if !v.Column.valid(seen) {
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
				return truncateRunes(strings.Join(strings.Fields(s), " "), 200)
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

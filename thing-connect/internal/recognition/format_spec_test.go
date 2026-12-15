package recognition

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestFormatSpecNormalizeResult(t *testing.T) {
	spec := DefaultMeetingFormat()

	t.Run("normalizes markdown fence, nulls, missing cols, extra keys, crlf, and scalars", func(t *testing.T) {
		raw := []byte("```json\n" + `{
			"brief": "会议讨论了发布计划。\r\n确认本周上线。",
			"decisions": ["统一接口", null, 2026],
			"todos": [
				{"task": "补齐单测", "owner": null, "extra_col": "ignore"},
				{"task": "压测验证", "owner": "张三", "due": 1220}
			],
			"extra_top_key": "ignored"
		}` + "\n```")
		out, err := spec.NormalizeResult(raw)
		if err != nil {
			t.Fatalf("NormalizeResult failed: %v", err)
		}
		if err := spec.ValidateResult(out); err != nil {
			t.Fatalf("normalized output failed strict ValidateResult: %v", err)
		}
		var parsed struct {
			Brief     string              `json:"brief"`
			Decisions []string            `json:"decisions"`
			Todos     []map[string]string `json:"todos"`
		}
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatalf("unmarshal normalized output: %v", err)
		}
		if parsed.Brief != "会议讨论了发布计划。\n确认本周上线。" {
			t.Fatalf("unexpected brief: %q", parsed.Brief)
		}
		if len(parsed.Decisions) != 2 || parsed.Decisions[0] != "统一接口" || parsed.Decisions[1] != "2026" {
			t.Fatalf("unexpected decisions: %#v", parsed.Decisions)
		}
		if len(parsed.Todos) != 2 || parsed.Todos[0]["owner"] != "" || parsed.Todos[0]["due"] != "" || parsed.Todos[1]["due"] != "1220" {
			t.Fatalf("unexpected todos: %#v", parsed.Todos)
		}
	})

	t.Run("fills missing optional fields when at least one schema field matches", func(t *testing.T) {
		out, err := spec.NormalizeResult([]byte(`{"brief":"仅有一段简短讨论。","decisions":"","todos":"  "}`))
		if err != nil {
			t.Fatalf("NormalizeResult failed: %v", err)
		}
		if err := spec.ValidateResult(out); err != nil {
			t.Fatalf("ValidateResult failed: %v", err)
		}
	})

	t.Run("unwraps single outer wrapper and maps chinese labels", func(t *testing.T) {
		raw := []byte(`{"会议纪要":{"摘要":"确认发布时间。","结论":["本周五发布"],"待办":[{"事项":"更新文档","负责人":"李四","截止时间":"周四"}]}}`)
		out, err := spec.NormalizeResult(raw)
		if err != nil {
			t.Fatalf("NormalizeResult failed: %v", err)
		}
		if err := spec.ValidateResult(out); err != nil {
			t.Fatalf("ValidateResult failed: %v", err)
		}
		var parsed struct {
			Brief     string              `json:"brief"`
			Decisions []string            `json:"decisions"`
			Todos     []map[string]string `json:"todos"`
		}
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatalf("unmarshal normalized output: %v", err)
		}
		if parsed.Brief != "确认发布时间。" || len(parsed.Decisions) != 1 || len(parsed.Todos) != 1 || parsed.Todos[0]["task"] != "更新文档" || parsed.Todos[0]["owner"] != "李四" {
			t.Fatalf("unexpected normalized output: %+v", parsed)
		}
	})

	t.Run("rejects unrelated json object with zero matching fields and reports keys", func(t *testing.T) {
		_, err := spec.NormalizeResult([]byte(`{"error":"something else","status":"fail"}`))
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid, got %v", err)
		}
		if !strings.Contains(err.Error(), "got_keys=[error,status]") {
			t.Fatalf("expected got_keys in error, got %v", err)
		}
	})

	t.Run("splits multiline string into list items", func(t *testing.T) {
		out, err := spec.NormalizeResult([]byte(`{"brief":"测试","decisions":"第一项结论\r\n第二项结论","todos":[]}`))
		if err != nil {
			t.Fatalf("NormalizeResult failed: %v", err)
		}
		var parsed struct {
			Decisions []string `json:"decisions"`
		}
		if err := json.Unmarshal(out, &parsed); err != nil {
			t.Fatal(err)
		}
		if len(parsed.Decisions) != 2 || parsed.Decisions[0] != "第一项结论" || parsed.Decisions[1] != "第二项结论" {
			t.Fatalf("unexpected decisions: %#v", parsed.Decisions)
		}
	})

	t.Run("rejects wrong field container types", func(t *testing.T) {
		for _, bad := range []string{
			`{"brief":["not a string"],"decisions":[],"todos":[]}`,
			`{"brief":"ok","decisions":{"k":"v"},"todos":[]}`,
			`{"brief":"ok","decisions":[],"todos":["not an object"]}`,
			`{"brief":"ok","brief":"dup","decisions":[],"todos":[]}`,
		} {
			if _, err := spec.NormalizeResult([]byte(bad)); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected ErrInvalid for %s, got %v", bad, err)
			}
		}
	})

	t.Run("example json passes strict validation", func(t *testing.T) {
		ex := spec.ExampleJSON()
		if err := spec.ValidateResult([]byte(ex)); err != nil {
			t.Fatalf("ExampleJSON() failed ValidateResult: %v (%s)", err, ex)
		}
	})

	t.Run("rich brief format validates and normalizes cleanly", func(t *testing.T) {
		rich := DefaultRichBriefFormat()
		if err := rich.Validate(); err != nil {
			t.Fatalf("DefaultRichBriefFormat().Validate() failed: %v", err)
		}
		ex := rich.ExampleJSON()
		if err := rich.ValidateResult([]byte(ex)); err != nil {
			t.Fatalf("rich ExampleJSON() failed ValidateResult: %v", err)
		}
		bad := FormatSpec{
			Title:  "非法样式",
			Fields: []Field{{Column: Column{Key: "a", Label: "标题"}, Type: "text", Display: "timeline"}},
		}
		if err := bad.Validate(); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid for mismatched display/type, got %v", err)
		}
	})
}

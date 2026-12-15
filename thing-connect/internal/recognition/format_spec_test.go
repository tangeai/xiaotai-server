package recognition

import (
	"encoding/json"
	"errors"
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

	t.Run("rejects unrelated json object with zero matching fields", func(t *testing.T) {
		if _, err := spec.NormalizeResult([]byte(`{"error":"something else"}`)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid, got %v", err)
		}
	})

	t.Run("rejects wrong field container types", func(t *testing.T) {
		for _, bad := range []string{
			`{"brief":["not a string"],"decisions":[],"todos":[]}`,
			`{"brief":"ok","decisions":"not an array","todos":[]}`,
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
}

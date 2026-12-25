package playercontrols

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMerge(t *testing.T) {
	d := json.RawMessage(`{"dpad":{"values":{"left":"L"}},"keys":[{"slot":"k7","visible":false,"label":"灯","mode":"hold"}]}`)
	o := json.RawMessage(`{"dpad":{"visible":false},"keys":[{"slot":"k7","visible":true,"label":"照明"}]}`)
	c := Merge(d, o)
	if c.DPad.Visible || c.DPad.Values["left"] != "L" || c.DPad.Values["up"] != "up" || !c.Keys[6].Visible || c.Keys[6].Label != "照明" || c.Keys[6].Mode != "hold" || c.Keys[0].Label != "K1" || Merge(d, nil).Keys[6].Visible {
		t.Fatal(c)
	}
}
func TestInvalid(t *testing.T) {
	for _, s := range []string{`{"center":{"field":"!"},"center":{}}`, `null`, `{}{}`, `{"keys":[null]}`, `{"center":null}`, `{"keys":[{"slot":"k1"},{"slot":"k1"}]}`, `{"keys":[{"slot":"K2"}]}`, `{"dpad":{"values":{"stop":null}}}`, `{"dpad":{"mode":"confirm"}}`, `{"center":{"label":" "}}`, `{"center":{"slot":"k1"}}`, `{"center":{"field":"a!"}}`, `{"center":{"value":"a\n"}}`, `{"center":{"MODE":"click"}}`, "{" + strings.Repeat(" ", 4095) + "}"} {
		if ValidatePatch([]byte(s)) == nil {
			t.Error(s)
		}
	}
}

func TestLabelLengths(t *testing.T) {
	for _, n := range []int{0, 1, 4, 5, 6, 7} {
		label := strings.Repeat("🔔", n)
		for raw, limit := range map[string]int{
			`{"center":{"label":"` + label + `"}}`:             4,
			`{"keys":[{"slot":"k7","label":"` + label + `"}]}`: 6,
		} {
			if (ValidatePatch([]byte(raw)) == nil) != (n > 0 && n <= limit) {
				t.Error(raw)
			}
		}
	}
	c := Merge([]byte(`{"center":{"label":"一键回中"},"keys":[{"slot":"k2","label":"远程控制测试"}]}`), []byte(`{"center":{"visible":false},"keys":[{"slot":"k2","mode":"hold"}]}`))
	if c.Center.Visible || c.Center.Label != "一键回中" || c.Keys[1].Label != "远程控制测试" || c.Keys[1].Mode != "hold" {
		t.Fatal(c)
	}
}

func TestDefaultCollapsed(t *testing.T) {
	expanded := json.RawMessage(`{"default_collapsed":false}`)
	collapsed := json.RawMessage(`{"default_collapsed":true}`)
	if !SystemDefault().Collapsed || !Merge(nil, nil).Collapsed {
		t.Fatal("unconfigured controls must start hidden")
	}
	if Merge(expanded, nil).Collapsed || Merge(collapsed, expanded).Collapsed || !Merge(expanded, collapsed).Collapsed {
		t.Fatal("explicit owner and device settings must take precedence in that order")
	}
}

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

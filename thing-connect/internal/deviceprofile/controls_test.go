package deviceprofile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestControls(t *testing.T) {
	for _, c := range []struct {
		scene, raw string
		ok         bool
	}{{"stream", "{}", true}, {"call", "{}", false}, {"voip", "{}", false}, {"stream", `{"unknown":true}`, false}, {"stream", "{" + strings.Repeat(" ", 4095) + "}", false}} {
		if (Validate(map[string]json.RawMessage{c.scene: json.RawMessage(`{"controls":` + c.raw + "}")}) == nil) != c.ok {
			t.Error(c)
		}
	}
}

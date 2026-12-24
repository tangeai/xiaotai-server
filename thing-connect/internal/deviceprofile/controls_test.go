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

func TestPublicCompactsStoredControlsBeforeSizeCheck(t *testing.T) {
	profile := `{"stream":{"controls":{` + strings.Repeat(" ", 4096) + `"center": {"label": "A B"}}}}`
	if got := string(Public(&profile)["stream"]["controls"]); got != `{"center":{"label":"A B"}}` {
		t.Fatalf("unexpected public controls %q", got)
	}
}

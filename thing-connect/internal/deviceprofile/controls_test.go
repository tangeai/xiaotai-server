package deviceprofile

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	var keys []string
	for i := 1; i <= 7; i++ {
		keys = append(keys, fmt.Sprintf(`{"slot":"k%d","label":"远程控制测试","value":"%s","confirm_text":"%s"}`, i, strings.Repeat("值", 64), strings.Repeat("请", 80)))
	}
	raw := `{"center":{"label":"一键回中","value":"A B","confirm_text":"确定回中吗"},"keys":[` + strings.Join(keys, ",") + `]}`
	// Pad within a string to keep the compact form just below the limit.
	raw = strings.Replace(raw, "A B", "A B"+strings.Repeat(" ", 4095-len(raw)), 1)
	var stored bytes.Buffer
	if err := json.Indent(&stored, []byte(raw), "", "  "); err != nil || stored.Len() <= 4096 {
		t.Fatal(err, stored.Len())
	}
	profile := `{"stream":{"controls":` + stored.String() + `}}`
	if got := string(Public(&profile)["stream"]["controls"]); got != raw {
		t.Fatalf("projected %d bytes, want %d", len(got), len(raw))
	}
}

func TestControlLabelBoundaries(t *testing.T) {
	for _, tc := range []struct {
		center, key string
		valid       bool
	}{
		{"", "灯", false}, {"灯", "", false}, {"灯", "🔔", true}, {"一键回中", "远程控制测🔔", true}, {"一键回中🔔", "灯", false}, {"灯", "远程控制测试🔔", false},
	} {
		raw := fmt.Sprintf(`{"controls":{"center":{"label":"%s"},"keys":[{"slot":"k1","label":"%s"}]}}`, tc.center, tc.key)
		if (Validate(map[string]json.RawMessage{"stream": []byte(raw)}) == nil) != tc.valid {
			t.Error(raw)
		}
	}
}

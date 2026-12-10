package rolefiles

import (
	"encoding/json"
	"testing"
)

func TestFileEditsKeepCredentialsInTheirOriginalScope(t *testing.T) {
	const credentialPath = "/service_config/config/tts/provider_params/api_key"
	const fixtureKey = "fixture-credential"
	for _, tc := range []struct {
		name  string
		field string
		keep  bool
	}{
		{name: "voice change", field: "voice_type", keep: true},
		{name: "endpoint change", field: "endpoint", keep: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := Document{Role: object{
				"name": "fixture",
				"service_config": object{"name": "fixture-service", "type": "custom-compose", "config": object{
					"tts": object{"provider": "fixture-provider", "provider_params": object{
						"audio": object{"voice_type": "voice-a", "endpoint": "https://old.example.test", "opaque": json.Number("9007199254740993")},
					}},
				}},
			}, Credentials: []string{credentialPath}}
			err := prepareEdits(&doc, []Edit{{
				Path:  []string{"service_config", "config", "tts", "provider_params", "audio", tc.field},
				Value: json.RawMessage(`"https://new.example.test"`),
			}}, map[string]string{credentialPath: fixtureKey})
			if err != nil {
				t.Fatal(err)
			}
			params, key := credentialDestination(doc.Role, credentialPath)
			if got := str(params[key]); (got == fixtureKey) != tc.keep {
				t.Fatal("credential did not stay within the original scope")
			}
			if got := fields(params["audio"])["opaque"]; got != json.Number("9007199254740993") {
				t.Fatalf("untouched numeric value changed: %v", got)
			}
		})
	}
}

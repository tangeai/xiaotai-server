package rolefiles

import (
	"encoding/json"
	"strings"
)

// PublicDefaultConfig projects the supported service settings of a role that
// every authenticated account can read. Endpoints and opaque provider
// extensions can carry credentials in formats we cannot safely redact.
func PublicDefaultConfig(serviceType string, raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	config, _ := decodeRecord(raw)
	service := object{"type": serviceType, "config": config}
	filterDefaultService(service)
	return encodePublic(service["config"])
}

func encodePublic(value any) json.RawMessage {
	data, _ := json.Marshal(value)
	return data
}

func PublicDefaultASR(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	config, _ := decodeRecord(raw)
	return encodePublic(publicFields(config, "hotwords"))
}

func PublicDefaultVoiceprint(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	config, _ := decodeRecord(raw)
	return encodePublic(publicFields(config, "enable"))
}

func filterDefaultService(service object) {
	config := fields(service["config"])
	switch service["type"] {
	case "custom-compose":
		projected := object{}
		for component, settings := range map[string][]string{
			"asr": {"model", "language"},
			"llm": {"model", "temperature"},
			"tts": {"model", "voice", "volume", "rate", "pitch", "language_hints"},
		} {
			if source := fields(config[component]); source != nil {
				dest := publicFields(source, "provider")
				if params := fields(source["provider_params"]); params != nil {
					p := publicFields(params, settings...)
					if component == "tts" && fields(params["audio"]) != nil {
						p["audio"] = publicFields(fields(params["audio"]), "voice_type", "speech_rate", "pitch_rate")
					}
					dest["provider_params"] = p
				}
				projected[component] = dest
			}
		}
		service["config"] = projected
	case "coze":
		service["config"] = publicFields(config, "app_id", "bot_id", "public_key_id", "workflow_id")
	case "qwen-agent":
		service["config"] = publicFields(config, "app_id", "workspace_id")
	default:
		delete(service, "config")
	}
}

// These fields have public scalar values or lists of public scalar values.
// Drop nested objects even under a familiar name.
func publicFields(source object, keys ...string) object {
	out := object{}
	for _, key := range keys {
		if value, ok := source[key]; ok && publicValue(value) {
			out[key] = value
		}
	}
	return out
}

func publicValue(value any) bool {
	switch v := value.(type) {
	case string:
		return !strings.Contains(v, "://") && !strings.HasPrefix(v, "//")
	case bool, json.Number, float64, nil:
		return true
	case []any:
		for _, item := range v {
			if _, nested := item.([]any); nested || !publicValue(item) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func PublicDefaultUserParams(params map[string]any) map[string]any {
	return publicFields(params, "description", "voice", "role_type_id", "role_type_revision", "role_type_custom")
}

// Neither import nor copy writes MCP configuration. Reuse is authorized
// against the current ID, and the file compares public settings only.
func publicMCP(record object) object {
	out := publicFields(record, "enabled")
	if config := fields(record["config"]); config != nil {
		public := publicFields(config, "enable", "name", "description", "type")
		if auth := fields(config["authentication"]); auth != nil {
			public["authentication"] = publicFields(auth, "type")
		}
		out["config"] = public
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

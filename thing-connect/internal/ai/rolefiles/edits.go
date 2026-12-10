package rolefiles

import (
	"encoding/json"
	"slices"
)

// Edit changes one value of the original file. A missing Value removes the
// field. Applying edits on the server preserves untouched JSON numbers.
type Edit struct {
	Path  []string        `json:"path"`
	Value json.RawMessage `json:"value,omitempty"`
}

func applyEdits(role object, edits []Edit) error {
	if len(edits) > 128 {
		return invalid("角色配置改动过多，请重新选择文件")
	}
	for _, edit := range edits {
		if !editablePath(edit.Path) {
			return invalid("导入草稿包含无法编辑的字段")
		}
		target := role
		for _, key := range edit.Path[:len(edit.Path)-1] {
			child := fields(target[key])
			if child == nil {
				child = object{}
				target[key] = child
			}
			target = child
		}
		name := edit.Path[len(edit.Path)-1]
		if len(edit.Value) == 0 {
			delete(target, name)
			continue
		}
		var value any
		if err := decode(edit.Value, &value); err != nil {
			return invalid("导入草稿包含无效的配置值")
		}
		target[name] = value
	}
	return validateRole(role)
}

func editablePath(path []string) bool {
	if len(path) == 0 || len(path) > 7 {
		return false
	}
	for _, key := range path {
		if key == "" || credentialKey(key) || key == "__proto__" || key == "constructor" || key == "prototype" {
			return false
		}
	}
	if len(path) == 1 {
		return path[0] == "name" || path[0] == "region"
	}
	switch path[0] {
	case "agent_config":
		return slices.Contains([]string{"ali_memory", "ali_rag", "device_plugins", "mcp_tools", "prompt", "video", "welcome_prompt", "welcome_text"}, path[1])
	case "user_params":
		return len(path) == 2 && slices.Contains([]string{"description", "voice", "role_type_id", "role_type_revision", "role_type_custom"}, path[1])
	case "service_config":
		return len(path) >= 3 && path[1] == "config" && (path[2] == "llm" || path[2] == "tts")
	default:
		return false
	}
}

func credentialScope(role object, path string) string {
	config := fields(fields(role["service_config"])["config"])
	switch path {
	case "/service_config/config/llm/provider_params/api_key", "/service_config/config/tts/provider_params/api_key":
		component := "llm"
		if path == "/service_config/config/tts/provider_params/api_key" {
			component = "tts"
		}
		before := fields(config[component])
		scope := make(object, len(before))
		for key, value := range before {
			scope[key] = value
		}
		params := fields(before["provider_params"])
		stable := make(object, len(params))
		for key, value := range params {
			switch {
			case key == "model", component == "tts" && slices.Contains([]string{"voice", "rate", "pitch"}, key):
				continue
			case component == "tts" && key == "audio":
				audio := fields(value)
				opaque := make(object, len(audio))
				for field, setting := range audio {
					if !slices.Contains([]string{"voice_type", "speech_rate", "pitch_rate"}, field) {
						opaque[field] = setting
					}
				}
				if len(opaque) > 0 {
					stable[key] = opaque
				}
			default:
				stable[key] = value
			}
		}
		scope["provider_params"] = stable
		encoded, _ := json.Marshal(scope)
		return string(encoded)
	default:
		return ""
	}
}

func prepareEdits(doc *Document, edits []Edit, credentials map[string]string) error {
	if len(edits) == 0 {
		return applyCredentials(*doc, credentials)
	}
	// Verify the original credentials, then only restore them at destinations
	// that still refer to the original provider and endpoint.
	if err := applyCredentials(*doc, credentials); err != nil {
		return err
	}
	var fieldsToRestore []string
	stripPrivate(doc.Role, "", &fieldsToRestore)
	original := make(map[string]string, len(fieldsToRestore))
	for _, path := range fieldsToRestore {
		original[path] = credentialScope(doc.Role, path)
	}
	if err := applyEdits(doc.Role, edits); err != nil {
		return err
	}
	doc.Credentials = make([]string, 0, len(fieldsToRestore))
	filtered := make(map[string]string, len(fieldsToRestore))
	for _, path := range fieldsToRestore {
		if destination, _ := credentialDestination(doc.Role, path); destination != nil && original[path] == credentialScope(doc.Role, path) {
			doc.Credentials = append(doc.Credentials, path)
			filtered[path] = credentials[path]
		}
	}
	return applyCredentials(*doc, filtered)
}

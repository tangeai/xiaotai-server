// Package rolefiles owns snapshots of role settings and the import workflow.
package rolefiles

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const MaxDocumentBytes = 256 << 10
const Version = 1

// UseNumber is essential for custom parameters with integers larger than 2^53.
type object = map[string]any

type Document struct {
	Version     int        `json:"version"`
	Role        object     `json:"role"`
	Resources   []Resource `json:"resources"`
	Credentials []string   `json:"credential_fields,omitempty"`
}

type Resource struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
	Data object `json:"config,omitempty"`
}

var roleKeys = []string{"name", "region", "avatar", "parent_role_id", "agent_config", "service_config", "user_params"}
var agentKeys = []string{"prompt", "welcome_text", "welcome_prompt", "video", "ali_rag", "ali_memory", "mcp_tools", "device_plugins", "asr", "voiceprint", "enable_emotion"}
var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.:-]{0,127}$`)

func (d Document) Encode() ([]byte, error) {
	encoded, err := json.MarshalIndent(d, "", "  ")
	if len(encoded) > MaxDocumentBytes {
		return nil, invalid("角色配置文件超过 256 KiB")
	}
	return encoded, err
}

func parseDocument(data []byte) (Document, error) {
	var doc Document
	if len(data) > MaxDocumentBytes {
		return doc, invalid("角色配置文件超过 256 KiB")
	}
	if err := decode(data, &doc); err != nil || doc.Version != Version {
		return doc, invalid("请选择版本为 1 的角色 JSON 配置文件")
	}
	if err := validateRole(doc.Role); err != nil {
		return doc, err
	}
	return doc, nil
}

func decode(data []byte, destination any) error {
	if !utf8.Valid(data) || !json.Valid(data) {
		return fmt.Errorf("invalid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	return decoder.Decode(destination)
}

func decodeRecord(data json.RawMessage) (object, error) {
	var result object
	if err := decode(data, &result); err != nil || result == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	return result, nil
}

func project(from object, keys ...string) object {
	out := make(object, len(keys))
	for _, key := range keys {
		if value, ok := from[key]; ok {
			out[key] = value
		}
	}
	return out
}

func fields(value any) object {
	result, _ := value.(object)
	return result
}

func str(value any) string {
	result, _ := value.(string)
	return result
}

func validateRole(role object) error {
	for key := range role {
		if !slices.Contains(roleKeys, key) {
			return invalid("文件包含角色只读字段或未知字段")
		}
	}
	for _, key := range []string{"name", "region", "avatar", "parent_role_id"} {
		if value := role[key]; value != nil {
			if _, ok := value.(string); !ok {
				return invalid("角色名称、地域、头像和父角色 ID 必须为文本")
			}
		}
	}
	for _, key := range []string{"agent_config", "service_config", "user_params"} {
		if role[key] != nil && fields(role[key]) == nil {
			return invalid("角色行为、服务配置和自定义参数必须为 JSON 对象")
		}
	}
	if name := str(role["name"]); strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 64 {
		return invalid("请提供 1 至 64 个字符的角色名称")
	}
	if utf8.RuneCountInString(strings.TrimSpace(str(role["region"]))) > 32 {
		return invalid("角色地域不能超过 32 个字符")
	}
	agent := fields(role["agent_config"])
	for key := range agent {
		if !slices.Contains(agentKeys, key) {
			return invalid("文件包含未知的角色行为配置")
		}
	}
	if memory := agent["ali_memory"]; memory != nil {
		config := fields(memory)
		if config == nil {
			return invalid("长期记忆配置必须为 JSON 对象")
		}
		for key := range config {
			if key != "enable" {
				return invalid("配置文件中的长期记忆只支持开关设置")
			}
		}
	}
	service := fields(role["service_config"])
	if strings.TrimSpace(str(service["name"])) == "" {
		return invalid("请提供完整的角色服务配置")
	}
	for key := range service {
		if key != "name" && key != "type" && key != "config" {
			return invalid("文件包含未知的角色服务字段")
		}
	}
	switch service["type"] {
	case "custom-compose":
	case "coze", "qwen-agent":
		if fields(service["config"]) == nil {
			return invalid("角色的第三方服务缺少完整配置")
		}
	default:
		return invalid("文件的角色服务类型不可用")
	}
	return nil
}

// stripPrivate removes structured credentials from cloud responses before they
// reach the file. Credentials in supported provider fields can be supplied by
// the importer separately. Sensitive URL parts are blocked for role config;
// the resource snapshot uses a public projection of the URL.
func stripPrivate(value any, path string, removed *[]string) {
	switch value := value.(type) {
	case object:
		for key, item := range value {
			pointer := path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
			if credentialKey(key) && item != nil && item != "" {
				*removed = append(*removed, pointer)
				delete(value, key)
				continue
			}
			if text, ok := item.(string); ok {
				if clean, changed := publicURL(text); changed {
					*removed = append(*removed, pointer)
					value[key] = clean
				}
			}
			stripPrivate(item, pointer, removed)
		}
	case []any:
		for i, item := range value {
			pointer := fmt.Sprintf("%s/%d", path, i)
			if text, ok := item.(string); ok {
				if clean, changed := publicURL(text); changed {
					*removed = append(*removed, pointer)
					value[i] = clean
				}
			}
			stripPrivate(item, pointer, removed)
		}
	}
}

func credentialKey(key string) bool {
	key = strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(key))
	switch key {
	case "authorization", "credential", "credentials", "cookie", "setcookie", "signature":
		return true
	}
	for _, suffix := range []string{"apikey", "appkey", "accesskey", "accesskeyid", "privatekey", "password", "secret", "secretkey", "secretkeyid", "token"} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

func publicURL(text string) (string, bool) {
	parsed, err := url.Parse(text)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return text, false
	}
	query := parsed.Query()
	changed := parsed.User != nil
	for key := range query {
		if credentialKey(key) || strings.EqualFold(key, "key") || strings.HasPrefix(strings.ToLower(key), "x-amz-") || strings.HasPrefix(strings.ToLower(key), "x-oss-") {
			query.Del(key)
			changed = true
		}
	}
	if !changed {
		return text, false
	}
	parsed.User = nil
	parsed.RawQuery = query.Encode()
	return parsed.String(), true
}

func credentialDestination(role object, path string) (object, string) {
	service := fields(role["service_config"])
	config := fields(service["config"])
	switch path {
	case "/service_config/config/api_key":
		if service["type"] == "coze" || service["type"] == "qwen-agent" {
			return config, "api_key"
		}
	case "/service_config/config/private_key":
		if service["type"] == "coze" {
			return config, "private_key"
		}
	default:
		segments := strings.Split(path, "/")
		if len(segments) == 6 && segments[1] == "service_config" && segments[2] == "config" &&
			service["type"] == "custom-compose" && slices.Contains([]string{"asr", "llm", "tts"}, segments[3]) &&
			segments[4] == "provider_params" && segments[5] == "api_key" {
			return fields(fields(config[segments[3]])["provider_params"]), "api_key"
		}
	}
	return nil, ""
}

func roleCredentials(role object, removed []string) ([]string, error) {
	for _, path := range removed {
		if destination, _ := credentialDestination(role, path); destination == nil {
			return nil, invalid("角色含配置文件无法迁移的私密字段，请移除该字段后重试")
		}
	}
	service := fields(role["service_config"])
	config := fields(service["config"])
	if service["type"] == "qwen-agent" {
		removed = append(removed, "/service_config/config/api_key")
	}
	if service["type"] == "coze" && !slices.Contains(removed, "/service_config/config/api_key") &&
		!slices.Contains(removed, "/service_config/config/private_key") {
		if str(config["public_key_id"]) != "" {
			removed = append(removed, "/service_config/config/private_key")
		} else {
			removed = append(removed, "/service_config/config/api_key")
		}
	}
	sort.Strings(removed)
	return slices.Compact(removed), nil
}

func applyCredentials(doc Document, credentials map[string]string) error {
	var embedded []string
	stripPrivate(doc.Role, "", &embedded)
	if len(embedded) != 0 {
		return invalid("请从配置文件移除密钥，并在导入时重新填写")
	}
	required, err := roleCredentials(doc.Role, slices.Clone(doc.Credentials))
	if err != nil {
		return err
	}
	if len(credentials) != len(required) {
		return invalid("请重新填写配置所需的服务凭据")
	}
	for _, path := range required {
		target, key := credentialDestination(doc.Role, path)
		if target == nil || strings.TrimSpace(credentials[path]) == "" {
			return invalid("请重新填写配置所需的服务凭据")
		}
		target[key] = credentials[path]
	}
	return nil
}

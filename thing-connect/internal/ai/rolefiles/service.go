package rolefiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"thing-connect/internal/ai"
)

type Kind string

const (
	Role      Kind = "role"
	MCP       Kind = "mcp"
	Global    Kind = "global_mcp"
	Plugin    Kind = "device_plugin"
	Knowledge Kind = "kb"
)

var (
	ErrUnavailable       = errors.New("AI 云服务暂不可用")
	ErrRejected          = errors.New("AI 云服务未接受角色配置，请检查服务配置、模型和音色")
	ErrMissingRole       = errors.New("角色不存在")
	ErrCleanup           = errors.New("角色导入失败，未能确认云端清理，请联系管理员")
	ErrCreateUnconfirmed = errors.New("云端未确认角色创建结果，请联系管理员核对后重试")
	ErrUpdateUnconfirmed = errors.New("云端未确认覆盖结果，可直接重试，或重新打开角色核对")
)

type InputError struct {
	message     string
	unavailable bool
}

func (e *InputError) Error() string { return e.message }
func invalid(message string) error  { return &InputError{message: message} }

type Cloud interface {
	ReadRoleFileRecord(context.Context, Kind, string) (json.RawMessage, error)
	ListDevicePluginNames(context.Context) (map[string]string, error)
	CreateRoleFromFile(context.Context, json.RawMessage) (string, error)
	UpdateRoleFromFile(context.Context, string, json.RawMessage) (json.RawMessage, error)
	RemoveRoleFromFile(context.Context, string) error
}

type Roles interface {
	WithAccount(context.Context, int64, func(context.Context) error) error
	CheckRole(context.Context, int64, string, bool) error
	RegisterImportedRole(context.Context, int64, string) error
}

type Resources interface {
	Exists(ctx context.Context, userID int64, kind, id string) (bool, error)
	HasOtherOwner(ctx context.Context, userID int64, kind, id string) (bool, error)
}

type Service struct {
	cloud       Cloud
	roles       Roles
	resources   Resources
	defaultRole string
	defaults    map[Kind][]string
}

func New(cloud Cloud, roles Roles, resources Resources, defaultRole string, defaults map[Kind][]string) *Service {
	return &Service{cloud: cloud, roles: roles, resources: resources, defaultRole: defaultRole, defaults: defaults}
}

func (s *Service) Export(ctx context.Context, user int64, id string) (Document, error) {
	if !idPattern.MatchString(id) {
		return Document{}, invalid("角色 ID 无效")
	}
	var doc Document
	err := s.roles.WithAccount(ctx, user, func(ctx context.Context) error {
		if id != s.defaultRole {
			if err := s.roles.CheckRole(ctx, user, id, false); err != nil {
				return err
			}
		}
		record, err := s.read(ctx, Role, id)
		if err != nil {
			return err
		}
		if record == nil {
			return ErrMissingRole
		}
		role := project(record, roleKeys...)
		if agent := fields(role["agent_config"]); agent != nil {
			config := project(agent, agentKeys...)
			if memory := fields(config["ali_memory"]); memory != nil {
				config["ali_memory"] = project(memory, "enable")
			}
			role["agent_config"] = config
		}
		if service := fields(role["service_config"]); service != nil {
			role["service_config"] = project(service, "name", "type", "config")
		}
		if err := validateRole(role); err != nil {
			return err
		}
		isDefault := id == s.defaultRole
		var removed []string
		if isDefault {
			removed = filterDefaultRole(role)
		}
		stripPrivate(role, "", &removed)
		credentials, err := roleCredentials(role, removed)
		if err != nil {
			return err
		}
		bindings := s.defaultBindings(ctx)
		if isDefault {
			sourceRefs, err := resourceRefs(role)
			if err != nil {
				return err
			}
			bindings = func() ([]resourceKey, error) { return sourceRefs, nil }
			if err := s.omitPrivateDefaultBindings(ctx, user, role, sourceRefs); err != nil {
				return err
			}
		}
		resources, err := s.resolve(ctx, user, role, bindings)
		if err != nil {
			return err
		}
		doc = Document{Version: Version, Role: role, Resources: resources, Credentials: credentials}
		return nil
	})
	return doc, err
}

func filterDefaultRole(role object) []string {
	service := fields(role["service_config"])
	paths := []string{
		"/service_config/config/api_key", "/service_config/config/private_key",
		"/service_config/config/asr/provider_params/api_key",
		"/service_config/config/llm/provider_params/api_key",
		"/service_config/config/tts/provider_params/api_key",
	}
	var needed []string
	for _, path := range paths {
		if config, key := credentialDestination(role, path); config[key] != nil && config[key] != "" {
			needed = append(needed, path)
		}
	}
	filterDefaultService(service)
	delete(role, "avatar")
	if params := fields(role["user_params"]); params != nil {
		role["user_params"] = PublicDefaultUserParams(params)
	}
	agent := fields(role["agent_config"])
	for key, allowed := range map[string]string{"asr": "hotwords", "voiceprint": "enable", "video": "enable", "ali_rag": "index_id", "ali_memory": "enable"} {
		if settings := fields(agent[key]); settings != nil {
			agent[key] = publicFields(settings, allowed)
		}
	}
	return needed
}

func (s *Service) omitPrivateDefaultBindings(ctx context.Context, user int64, role object, refs []resourceKey) error {
	omitted := make(map[resourceKey]bool)
	for _, ref := range refs {
		if ref.kind != Knowledge && ref.kind != MCP && ref.kind != Plugin {
			continue
		}
		allowed, err := CanExposeDefaultBinding(ctx, s.resources, user, ref.kind, ref.id, slices.Contains(s.defaults[ref.kind], ref.id))
		if err != nil {
			return err
		}
		if !allowed {
			omitted[ref] = true
		}
	}
	removeRoleResources(&Document{Role: role}, omitted)
	return nil
}

// CanExposeDefaultBinding applies to a resource already linked by the
// configured default role. Knowledge always requires a direct grant.
func CanExposeDefaultBinding(ctx context.Context, resources Resources, user int64, kind Kind, id string, shared bool) (bool, error) {
	if !idPattern.MatchString(id) {
		return false, nil
	}
	if shared {
		return true, nil
	}
	if kind == Knowledge {
		return resources.Exists(ctx, user, string(kind), id)
	}
	private, err := resources.HasOtherOwner(ctx, user, string(kind), id)
	if err != nil || !private {
		return !private && err == nil, err
	}
	return resources.Exists(ctx, user, string(kind), id)
}

type Imported struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ResourceRef struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
}

type ResourceIssue struct {
	ResourceRef
	Name    string `json:"name,omitempty"`
	Message string `json:"message"`
}

func (s *Service) Import(ctx context.Context, user int64, data []byte, credentials map[string]string, edits []Edit, remove []ResourceRef) (Imported, error) {
	var imported Imported
	err := s.roles.WithAccount(ctx, user, func(ctx context.Context) error {
		doc, err := s.validateImport(ctx, user, "", data, credentials, edits, remove, nil)
		if err != nil {
			return err
		}
		payload, err := json.Marshal(doc.Role)
		if err != nil {
			return err
		}
		id, err := s.cloud.CreateRoleFromFile(ctx, payload)
		if err != nil {
			return err
		}
		if !idPattern.MatchString(id) {
			return fmt.Errorf("%w: cloud returned an invalid role ID", ErrCreateUnconfirmed)
		}
		// Once the cloud acknowledges creation, finish registration even if the
		// browser disconnects. Account locking stays held until registration
		// or compensation completes.
		commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		if err = s.roles.RegisterImportedRole(commitCtx, user, id); err != nil {
			if s.roles.CheckRole(commitCtx, user, id, false) == nil {
				imported = Imported{ID: id, Name: str(doc.Role["name"])}
				return nil
			}
			cleanupCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stop()
			var cleanupErr error
			for attempt := 0; attempt < 3 && cleanupCtx.Err() == nil; attempt++ {
				cleanupErr = s.cloud.RemoveRoleFromFile(cleanupCtx, id)
				if cleanupErr == nil {
					return err
				}
			}
			return fmt.Errorf("imported role %s: %w", id, errors.Join(ErrCleanup, err, cleanupErr))
		}
		imported = Imported{ID: id, Name: str(doc.Role["name"])}
		return nil
	})
	return imported, err
}

// Preview returns file settings for an editor draft without writing the role.
func (s *Service) Preview(ctx context.Context, user int64, id string, data []byte, credentials map[string]string, remove []ResourceRef) (map[string]any, error) {
	var role object
	err := s.roles.WithAccount(ctx, user, func(ctx context.Context) error {
		preview := importPreview{pluginRefs: []ai.PluginRef{}}
		doc, err := s.validateImport(ctx, user, id, data, credentials, nil, remove, &preview)
		if err != nil {
			return err
		}
		role = doc.Role
		var removed []string
		stripPrivate(role, "", &removed)
		role["device_plugin_refs"] = preview.pluginRefs
		if len(preview.issues) != 0 {
			role["resource_issues"] = preview.issues
		}
		return nil
	})
	return role, err
}

func (s *Service) Overwrite(ctx context.Context, user int64, id string, data []byte, credentials map[string]string, edits []Edit, remove []ResourceRef) (json.RawMessage, error) {
	var updated json.RawMessage
	err := s.roles.WithAccount(ctx, user, func(ctx context.Context) error {
		doc, err := s.validateImport(ctx, user, id, data, credentials, edits, remove, nil)
		if err != nil {
			return err
		}
		agent := fields(doc.Role["agent_config"])
		if agent == nil {
			agent = object{}
			doc.Role["agent_config"] = agent
		}
		if _, ok := agent["ali_rag"]; !ok {
			agent["ali_rag"] = nil
		}
		payload, err := json.Marshal(doc.Role)
		if err != nil {
			return err
		}
		updated, err = s.cloud.UpdateRoleFromFile(ctx, id, payload)
		return err
	})
	return updated, err
}

type importPreview struct {
	issues     []ResourceIssue
	pluginRefs []ai.PluginRef
}

func (s *Service) validateImport(ctx context.Context, user int64, id string, data []byte, credentials map[string]string, edits []Edit, remove []ResourceRef, preview *importPreview) (Document, error) {
	if id != "" {
		if !idPattern.MatchString(id) {
			return Document{}, invalid("角色 ID 无效")
		}
		if id == s.defaultRole {
			return Document{}, ai.ErrRoleForbidden
		}
		if err := s.roles.CheckRole(ctx, user, id, false); err != nil {
			return Document{}, err
		}
	}
	doc, err := parseDocument(data)
	if err != nil {
		return Document{}, err
	}
	if id != "" {
		if str(doc.Role["parent_role_id"]) == id {
			return Document{}, invalid("父角色不能指向当前角色")
		}
		current, err := s.read(ctx, Role, id)
		if err != nil {
			return Document{}, err
		}
		if current == nil {
			return Document{}, ErrMissingRole
		}
		region := str(current["region"])
		if provided := str(doc.Role["region"]); provided != "" && provided != region {
			return Document{}, invalid("文件角色的地域与当前角色不同。请在「＋ 创建角色」中从文件导入新角色。")
		}
		if region == "" {
			delete(doc.Role, "region")
		} else {
			doc.Role["region"] = region
		}
	}
	bindings := s.defaultBindings(ctx)
	if err := s.validateResources(ctx, user, &doc, remove, preview, bindings); err != nil {
		return Document{}, err
	}
	for _, edit := range edits {
		if id != "" && len(edit.Path) == 1 && edit.Path[0] == "region" {
			return Document{}, invalid("现有角色的地域不能修改")
		}
	}
	if err := prepareEdits(&doc, edits, credentials); err != nil {
		return Document{}, err
	}
	if len(edits) > 0 {
		if _, err := s.resolve(ctx, user, doc.Role, bindings); err != nil {
			return Document{}, err
		}
	}
	return doc, nil
}

func (s *Service) validateResources(ctx context.Context, user int64, doc *Document, remove []ResourceRef, preview *importPreview, bindings defaultBindings) error {
	refs, err := resourceRefs(doc.Role)
	if err != nil {
		return err
	}
	if len(doc.Resources) != len(refs) {
		return invalid("文件的资源配置清单和角色关联不一致，请重新导出角色")
	}
	byID := make(map[resourceKey]Resource, len(doc.Resources))
	for _, resource := range doc.Resources {
		key := roleResourceKey(resource.Kind, resource.ID)
		if _, duplicate := byID[key]; duplicate {
			return invalid("文件的资源配置清单和角色关联不一致，请重新导出角色")
		}
		byID[key] = resource
	}
	omitted := make(map[resourceKey]bool, len(remove))
	for _, item := range remove {
		key := roleResourceKey(item.Kind, item.ID)
		if previous, ok := byID[key]; !ok || previous.Kind != item.Kind || !idPattern.MatchString(item.ID) {
			return invalid("要移除的关联须来自当前角色文件")
		}
		omitted[key] = true
	}
	for _, ref := range refs {
		previous, ok := byID[ref]
		if !ok {
			return invalid("文件的资源配置清单和角色关联不一致，请重新导出角色")
		}
		if omitted[ref] {
			continue
		}
		resource, err := s.resolveOne(ctx, user, resourceKey{previous.Kind, ref.id}, true, bindings)
		if err != nil {
			var issue *InputError
			if preview != nil && errors.As(err, &issue) && issue.unavailable {
				name := str(previous.Data["name"])
				if previous.Kind == MCP {
					name = str(fields(previous.Data["config"])["name"])
				}
				name, _ = publicURL(name)
				preview.issues = append(preview.issues, ResourceIssue{ResourceRef{previous.Kind, ref.id}, name, issue.Error()})
				continue
			}
			return err
		}
		if previous.Kind == MCP {
			// Version 1 files can contain a legacy MCP address projection.
			previous.Data = publicMCP(previous.Data)
		}
		if !reflect.DeepEqual(previous.Data, resource.Data) {
			return dependency(previous.Kind, ref.id, "与文件中的设置不一致，请核对资源后重新导出角色")
		}
		if preview != nil && resource.Kind == Plugin {
			preview.pluginRefs = append(preview.pluginRefs, ai.PluginRef{ID: ref.id, Name: str(resource.Data["name"])})
		}
	}
	if len(omitted) != 0 {
		removeRoleResources(doc, omitted)
	}
	return nil
}

func roleResourceKey(kind Kind, id string) resourceKey {
	if kind == Global {
		kind = MCP
	}
	return resourceKey{kind, id}
}

func removeRoleResources(doc *Document, omitted map[resourceKey]bool) {
	doc.Resources = slices.DeleteFunc(doc.Resources, func(resource Resource) bool {
		return omitted[roleResourceKey(resource.Kind, resource.ID)]
	})
	if omitted[resourceKey{Role, str(doc.Role["parent_role_id"])}] {
		doc.Role["parent_role_id"] = ""
	}
	agent := fields(doc.Role["agent_config"])
	if omitted[resourceKey{Knowledge, str(fields(agent["ali_rag"])["index_id"])}] {
		agent["ali_rag"] = nil
	}
	for _, list := range []struct {
		field string
		kind  Kind
	}{{"mcp_tools", MCP}, {"device_plugins", Plugin}} {
		if ids, ok := agent[list.field].([]any); ok {
			agent[list.field] = slices.DeleteFunc(ids, func(id any) bool {
				return omitted[resourceKey{list.kind, str(id)}]
			})
		}
	}
}

type resourceKey struct {
	kind Kind
	id   string
}

func resourceRefs(role object) ([]resourceKey, error) {
	agent := fields(role["agent_config"])
	refs := []resourceKey{}
	if id := str(role["parent_role_id"]); id != "" {
		refs = append(refs, resourceKey{Role, id})
	}
	if index := agent["ali_rag"]; index != nil {
		id := str(fields(index)["index_id"])
		if id == "" {
			return nil, invalid("知识库关联缺少索引 ID")
		}
		refs = append(refs, resourceKey{Knowledge, id})
	}
	for _, list := range []struct {
		field string
		kind  Kind
	}{{"mcp_tools", MCP}, {"device_plugins", Plugin}} {
		if agent[list.field] == nil {
			continue
		}
		ids, ok := agent[list.field].([]any)
		if !ok {
			return nil, invalid("MCP 工具和设备插件关联须使用 ID 列表")
		}
		for _, value := range ids {
			refs = append(refs, resourceKey{list.kind, str(value)})
		}
	}
	unique := make([]resourceKey, 0, len(refs))
	seen := make(map[resourceKey]bool, len(refs))
	for _, ref := range refs {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		unique = append(unique, ref)
	}
	return unique, nil
}

type defaultBindings func() ([]resourceKey, error)

func (s *Service) defaultBindings(ctx context.Context) defaultBindings {
	return sync.OnceValues(func() ([]resourceKey, error) {
		if s.defaultRole == "" {
			return nil, nil
		}
		record, err := s.read(ctx, Role, s.defaultRole)
		if err != nil {
			return nil, fmt.Errorf("读取当前默认角色关联: %w", err)
		}
		var refs []resourceKey
		agent := fields(record["agent_config"])
		for field, kind := range map[string]Kind{"mcp_tools": MCP, "device_plugins": Plugin} {
			ids, _ := agent[field].([]any)
			for _, id := range ids {
				refs = append(refs, resourceKey{kind, str(id)})
			}
		}
		return refs, nil
	})
}

// ValidateBindings applies the same current resource permissions to ordinary
// role writes and file writes. The caller keeps the original write payload.
func (s *Service) ValidateBindings(ctx context.Context, user int64, data json.RawMessage) error {
	role, err := decodeRecord(data)
	if err != nil {
		return invalid("请提交有效的角色关联")
	}
	_, err = s.resolve(ctx, user, role, s.defaultBindings(ctx))
	return err
}

// PluginDocumentation reads one plugin linked by a role the caller may view.
// Neither the role's other attachments nor their availability are relevant.
func (s *Service) PluginDocumentation(ctx context.Context, user int64, roleID, pluginID string) (map[string]any, error) {
	if !idPattern.MatchString(roleID) || !idPattern.MatchString(pluginID) {
		return nil, invalid("角色或设备插件 ID 无效")
	}
	if roleID != s.defaultRole {
		if err := s.roles.CheckRole(ctx, user, roleID, false); err != nil {
			return nil, err
		}
	}
	role, err := s.read(ctx, Role, roleID)
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, ErrMissingRole
	}
	ids, _ := fields(role["agent_config"])["device_plugins"].([]any)
	if !slices.ContainsFunc(ids, func(value any) bool { return str(value) == pluginID }) {
		return nil, ai.ErrRoleForbidden
	}
	ref := resourceKey{Plugin, pluginID}
	bindings := s.defaultBindings(ctx)
	if roleID == s.defaultRole {
		bindings = func() ([]resourceKey, error) { return []resourceKey{ref}, nil }
	}
	plugin, err := s.resolveOne(ctx, user, ref, true, bindings)
	return plugin.Data, err
}

func (s *Service) canReuseDefaultBinding(ctx context.Context, user int64, ref resourceKey, bindings defaultBindings) (bool, error) {
	if ref.kind != MCP && ref.kind != Plugin {
		return false, nil
	}
	refs, err := bindings()
	if err != nil || !slices.Contains(refs, ref) {
		return false, err
	}
	// The configured role authorizes reusing the binding. A resource mapped
	// to a different account still requires an explicit sharing grant.
	private, err := s.resources.HasOtherOwner(ctx, user, string(ref.kind), ref.id)
	return !private && err == nil, err
}

func (s *Service) canAccess(ctx context.Context, user int64, ref resourceKey) (bool, error) {
	if slices.Contains(s.defaults[ref.kind], ref.id) {
		return true, nil
	}
	return s.resources.Exists(ctx, user, string(ref.kind), ref.id)
}

func (s *Service) resolve(ctx context.Context, user int64, role object, bindings defaultBindings) ([]Resource, error) {
	refs, err := resourceRefs(role)
	if err != nil {
		return nil, err
	}
	resolved := make([]Resource, 0, len(refs))
	for _, ref := range refs {
		resource, err := s.resolveOne(ctx, user, ref, false, bindings)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, resource)
	}
	return resolved, nil
}

func (s *Service) resolveOne(ctx context.Context, user int64, ref resourceKey, declaredKind bool, bindings defaultBindings) (Resource, error) {
	kind, id := ref.kind, ref.id
	if !idPattern.MatchString(id) {
		return Resource{}, invalid("角色关联包含无效的资源 ID")
	}
	if kind == Role {
		if id != s.defaultRole {
			err := s.roles.CheckRole(ctx, user, id, false)
			if errors.Is(err, ai.ErrRoleForbidden) || errors.Is(err, ai.ErrRoleDeleting) {
				return Resource{}, unavailableResource(kind, id, "不可访问，请先取得父角色的使用权限")
			}
			if err != nil {
				return Resource{}, err
			}
		}
	}
	reuseBinding := false
	if kind != Role && kind != Global {
		owned, err := s.canAccess(ctx, user, ref)
		if err != nil {
			return Resource{}, err
		}
		if !owned {
			reuseBinding, err = s.canReuseDefaultBinding(ctx, user, ref, bindings)
			if err != nil {
				return Resource{}, err
			}
			if !reuseBinding {
				if kind != MCP || declaredKind {
					return Resource{}, unavailableResource(kind, id, "不可访问，请检查资源是否存在及其归属")
				}
				kind = Global
			}
		}
	}
	if kind == Global {
		private, err := s.resources.HasOtherOwner(ctx, user, string(MCP), id)
		if err != nil {
			return Resource{}, err
		}
		if private {
			return Resource{}, unavailableResource(kind, id, "不可访问，请检查资源是否存在及其归属")
		}
	}
	record, err := s.read(ctx, kind, id)
	// A default binding can point to either app MCP or global MCP.
	if reuseBinding && !declaredKind && kind == MCP && err == nil && record == nil {
		kind = Global
		record, err = s.read(ctx, kind, id)
	}
	if err != nil {
		return Resource{}, fmt.Errorf("%s: %w", resourceLabel(kind), err)
	}
	if record == nil {
		return Resource{}, unavailableResource(kind, id, "不可用，请检查资源是否存在及其归属")
	}
	var snapshot object
	switch kind {
	case Role:
		if str(record["parent_role_id"]) != "" {
			return Resource{}, dependency(kind, id, "存在上级角色，请选择一级父角色")
		}
	case MCP:
		snapshot = publicMCP(record)
	case Global:
		snapshot = project(record, "name", "description")
	case Plugin:
		snapshot = project(record, "name", "action", "description", "input_params", "return_params")
	case Knowledge:
		snapshot = project(record, "name", "description", "document_ids")
	}
	var removed []string
	stripPrivate(snapshot, "", &removed)
	if len(snapshot) == 0 {
		snapshot = nil
	}
	return Resource{Kind: kind, ID: id, Data: snapshot}, nil
}

func (s *Service) read(ctx context.Context, kind Kind, id string) (object, error) {
	data, err := s.cloud.ReadRoleFileRecord(ctx, kind, id)
	if err != nil || len(data) == 0 {
		return nil, err
	}
	record, err := decodeRecord(data)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid resource data", ErrUnavailable)
	}
	return record, nil
}

func resourceLabel(kind Kind) string {
	switch kind {
	case Role:
		return "父角色"
	case MCP, Global:
		return "MCP 工具"
	case Plugin:
		return "设备插件"
	case Knowledge:
		return "知识库"
	default:
		return "资源"
	}
}

func dependency(kind Kind, id, message string) error {
	return invalid(fmt.Sprintf("%s %s %s", resourceLabel(kind), id, message))
}

func unavailableResource(kind Kind, id, message string) error {
	return &InputError{message: fmt.Sprintf("%s %s %s", resourceLabel(kind), id, message), unavailable: true}
}

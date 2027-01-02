package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/ai/rolefiles"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/tirtcapi"
	"thing-connect/internal/userauth"
)

func (h *AgentHandler) SetRoleFileStore(store rolefiles.Roles) {
	h.roleFileStore = store
}

func (h *AgentHandler) roleFiles(c *gin.Context, runtime agentRuntime) *rolefiles.Service {
	if h.roleFileStore == nil || h.userResourceStore == nil || runtime.api == nil {
		apiresp.Fail(c, http.StatusServiceUnavailable, 503, "角色文件服务暂不可用")
		return nil
	}
	return h.roleFileService(runtime)
}

func (h *AgentHandler) roleFileService(runtime agentRuntime) *rolefiles.Service {
	defaults := make(map[rolefiles.Kind][]string, len(runtime.defaultResources))
	for kind, refs := range runtime.defaultResources {
		for _, resource := range refs {
			defaults[rolefiles.Kind(kind)] = append(defaults[rolefiles.Kind(kind)], resource.ID)
		}
	}
	return rolefiles.New(runtime.api, h.roleFileStore, h.userResourceStore, runtime.defaultRoleID, defaults)
}

func (h *AgentHandler) validateRoleBindings(c *gin.Context, runtime agentRuntime, input tirtcapi.RoleInput) bool {
	agent := input.AgentConfig
	if input.ParentRoleID == "" && (agent == nil || agent.AliRAG == nil && len(agent.MCPTools) == 0 && len(agent.DevicePlugins) == 0) {
		return true
	}
	service := h.roleFiles(c, runtime)
	if service == nil {
		return false
	}
	data, err := json.Marshal(input)
	if err != nil {
		apiresp.BadParam(c, "请提交有效的角色关联")
		return false
	}
	if err := service.ValidateBindings(c.Request.Context(), userauth.UserID(c), data); err != nil {
		roleFileError(c, err)
		return false
	}
	return true
}

func (h *AgentHandler) getRolePluginDocumentation(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service := h.roleFiles(c, h.active())
	if service == nil {
		return
	}
	config, err := service.PluginDocumentation(c.Request.Context(), userauth.UserID(c), c.Param("id"), c.Param("plugin_id"))
	if err != nil {
		roleFileError(c, err)
		return
	}
	apiresp.OK(c, config)
}

func (h *AgentHandler) exportRoleFile(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service := h.roleFiles(c, h.active())
	if service == nil {
		return
	}
	doc, err := service.Export(c.Request.Context(), userauth.UserID(c), c.Param("id"))
	if err != nil {
		roleFileError(c, err)
		return
	}
	body, err := doc.Encode()
	if err != nil {
		roleFileError(c, err)
		return
	}
	apiresp.OK(c, gin.H{"document": string(body)})
}

func (h *AgentHandler) importRoleFile(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service := h.roleFiles(c, h.active())
	if service == nil {
		return
	}
	input, ok := readRoleFileInput(c)
	if !ok {
		return
	}
	role, err := service.Import(c.Request.Context(), userauth.UserID(c), []byte(input.Document), input.Credentials, input.Edits, input.RemoveResources)
	if err != nil {
		roleFileError(c, err)
		return
	}
	apiresp.OK(c, role)
}

func (h *AgentHandler) overwriteRoleFile(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service := h.roleFiles(c, h.active())
	if service == nil {
		return
	}
	input, ok := readRoleFileInput(c)
	if !ok {
		return
	}
	role, err := service.Overwrite(c.Request.Context(), userauth.UserID(c), c.Param("id"), []byte(input.Document), input.Credentials, input.Edits, input.RemoveResources)
	if err != nil {
		roleFileError(c, err)
		return
	}
	apiresp.OK(c, role)
}

func (h *AgentHandler) previewRoleFile(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service := h.roleFiles(c, h.active())
	if service == nil {
		return
	}
	input, ok := readRoleFileInput(c)
	if !ok {
		return
	}
	if len(input.Edits) != 0 {
		apiresp.BadParam(c, "角色文件预览只接受文件原文、服务凭据和要移除的资源")
		return
	}
	role, err := service.Preview(c.Request.Context(), userauth.UserID(c), c.Param("id"), []byte(input.Document), input.Credentials, input.RemoveResources)
	if err != nil {
		roleFileError(c, err)
		return
	}
	apiresp.OK(c, role)
}

type roleFileInput struct {
	Document        string                  `json:"document"`
	Credentials     map[string]string       `json:"credentials"`
	Edits           []rolefiles.Edit        `json:"edits,omitempty"`
	RemoveResources []rolefiles.ResourceRef `json:"remove_resources,omitempty"`
}

func readRoleFileInput(c *gin.Context) (roleFileInput, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	var input roleFileInput
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		apiresp.BadParam(c, "请提交有效的角色 JSON 配置文件")
		return roleFileInput{}, false
	}
	return input, true
}

func roleFileError(c *gin.Context, err error) {
	var input *rolefiles.InputError
	switch {
	case errors.As(err, &input):
		apiresp.BadParam(c, input.Error())
	case errors.Is(err, rolefiles.ErrRejected):
		apiresp.BadParam(c, rolefiles.ErrRejected.Error())
	case errors.Is(err, rolefiles.ErrMissingRole):
		apiresp.Fail(c, http.StatusNotFound, 40400, rolefiles.ErrMissingRole.Error())
	case errors.Is(err, rolefiles.ErrUpdateUnconfirmed):
		slog.WarnContext(c.Request.Context(), "role file update unconfirmed", "err", err)
		apiresp.Fail(c, http.StatusBadGateway, 50200, rolefiles.ErrUpdateUnconfirmed.Error())
	case errors.Is(err, rolefiles.ErrUnavailable), errors.Is(err, rolefiles.ErrCleanup), errors.Is(err, rolefiles.ErrCreateUnconfirmed):
		slog.WarnContext(c.Request.Context(), "role file operation failed", "err", err)
		message := rolefiles.ErrUnavailable.Error()
		if errors.Is(err, rolefiles.ErrCleanup) {
			message = rolefiles.ErrCleanup.Error()
		}
		if errors.Is(err, rolefiles.ErrCreateUnconfirmed) {
			message = rolefiles.ErrCreateUnconfirmed.Error()
		}
		apiresp.Fail(c, http.StatusBadGateway, 50200, message)
	default:
		roleMutationError(c, err)
	}
}

package handler

import (
	"context"
	"fmt"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/ai"
	"thing-connect/internal/apiresp"
)

func (h *AgentHandler) getDeviceRoleChoices(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h.roleSummary == nil {
		apiresp.Internal(c, "设备角色暂不可用")
		return
	}
	runtime := h.active()
	choices, err := h.roleSummary.Choices(c.Request.Context(), c.Param("device_id"), currentUserID(c), runtime.defaultRoleID, func(ctx context.Context, id string) (string, error) {
		role, err := runtime.api.GetRole(ctx, id)
		if err != nil {
			return "", fmt.Errorf("%w: %w", ai.ErrRoleUpstream, err)
		}
		if role == nil {
			return "", nil
		}
		return role.Name, nil
	})
	if err != nil {
		roleMutationError(c, err)
		return
	}
	apiresp.OK(c, choices)
}

func (h *AgentHandler) putDeviceRoleChoice(c *gin.Context) {
	var input struct {
		Mode string `json:"mode"`
	}
	if c.ShouldBindJSON(&input) != nil || input.Mode != "default" && input.Mode != "assigned" {
		apiresp.BadParam(c, "请选择设备已配置角色或默认角色")
		return
	}
	if h.roleSummary == nil {
		apiresp.Internal(c, "设备角色暂不可用")
		return
	}
	if err := h.roleSummary.Choose(c.Request.Context(), c.Param("device_id"), currentUserID(c), h.defaultRole(), input.Mode == "default"); err != nil {
		roleMutationError(c, err)
		return
	}
	apiresp.OK(c, nil)
}

package handler

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/ai"
	"thing-connect/internal/ai/rolereads"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/userauth"
)

func (h *AgentHandler) getDeviceRoleChoices(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h.roleSummary == nil {
		apiresp.Internal(c, "设备角色暂不可用")
		return
	}
	runtime := h.active()
	choices, err := h.roleSummary.Choices(c.Request.Context(), c.Param("device_id"), userauth.UserID(c), runtime.defaultRoleID, func(ctx context.Context, id string) (string, error) {
		role, err := rolereads.Read(ctx, runtime.api, id)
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
	apiresp.Fail(c, http.StatusForbidden, 40300, "请由设备主人在设备页面切换 AI 角色")
}

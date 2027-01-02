package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/userauth"
)

func RegisterDeviceShares(r *gin.Engine, auth gin.HandlerFunc, shares *deviceshare.Service) {
	group := r.Group("/v1/user/device/shares", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
	}, auth)
	group.GET("", func(c *gin.Context) {
		rows, err := shares.ReceivedDevices(c.Request.Context(), userauth.UserID(c))
		shareResult(c, rows, err)
	})
	group.GET("/manage", func(c *gin.Context) {
		device := c.Query("device_id")
		if device == "" || len(device) > 64 {
			apiresp.BadParam(c, "设备 ID 无效")
			return
		}
		rows, err := shares.ManageDevice(c.Request.Context(), userauth.UserID(c), device)
		shareResult(c, rows, err)
	})
	group.POST("/invites", func(c *gin.Context) {
		var request struct {
			DeviceID string `json:"device_id" binding:"required,max=64"`
		}
		if !shareBody(c, &request) {
			return
		}
		invite, err := shares.CreateInvite(c.Request.Context(), userauth.UserID(c), request.DeviceID)
		shareResult(c, invite, err)
	})
	group.POST("/preview", func(c *gin.Context) {
		var request struct {
			Token string `json:"token" binding:"required"`
		}
		if !shareBody(c, &request) {
			return
		}
		preview, err := shares.PreviewInvite(c.Request.Context(), userauth.UserID(c), request.Token)
		shareResult(c, preview, err)
	})
	group.POST("/claim", func(c *gin.Context) {
		var request struct {
			Token string `json:"token" binding:"required"`
		}
		if !shareBody(c, &request) {
			return
		}
		id, err := shares.ClaimInvite(c.Request.Context(), userauth.UserID(c), request.Token)
		shareResult(c, gin.H{"share_id": strconv.FormatInt(id, 10)}, err)
	})
	group.DELETE("/invites/:id", func(c *gin.Context) {
		if id := shareID(c); id > 0 {
			shareResult(c, nil, shares.CancelInvite(c.Request.Context(), userauth.UserID(c), id))
		}
	})
	group.DELETE("/grants/:id", func(c *gin.Context) {
		if id := shareID(c); id > 0 {
			shareResult(c, nil, shares.RevokeShare(c.Request.Context(), userauth.UserID(c), id))
		}
	})
	group.DELETE("/received/:id", func(c *gin.Context) {
		if id := shareID(c); id > 0 {
			shareResult(c, nil, shares.LeaveShare(c.Request.Context(), userauth.UserID(c), id))
		}
	})
}

func shareBody(c *gin.Context, request any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	if err := c.ShouldBindJSON(request); err != nil {
		// Parser errors can include raw values. Invitation tokens stay out of logs.
		apiresp.BadParam(c, "分享请求格式有误，请检查参数")
		return false
	}
	return true
}

func shareID(c *gin.Context) int64 {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		apiresp.BadParam(c, "分享编号无效")
		return 0
	}
	return id
}

func shareResult(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		apiresp.OK(c, data)
	case errors.Is(err, deviceshare.ErrForbidden):
		apiresp.Fail(c, http.StatusForbidden, 40300, "当前账号无法执行该设备分享操作")
	case errors.Is(err, deviceshare.ErrUnavailable):
		apiresp.Fail(c, http.StatusNotFound, 40401, "邀请或分享已失效，请刷新列表或请设备主人生成新码")
	case errors.Is(err, deviceshare.ErrAlreadyShared):
		apiresp.Fail(c, http.StatusConflict, 409, "当前账号已获得该设备的共享访问")
	case errors.Is(err, deviceshare.ErrPresenceUnavailable):
		slog.WarnContext(c.Request.Context(), "shared device presence unavailable", "err", err)
		apiresp.Fail(c, http.StatusServiceUnavailable, 503, "设备在线状态暂不可用，请稍后刷新")
	default:
		apiresp.Internal(c, fmt.Sprintf("device sharing: %v", err))
	}
}

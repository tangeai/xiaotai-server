package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/devicewatch"
)

func RegisterDeviceWatch(r *gin.Engine, service *devicewatch.Service, secret string) {
	r.POST("/v1/device/watch/lease", func(c *gin.Context) {
		device, ok := deviceIdentity(c, secret)
		if !ok {
			return
		}
		var input struct {
			Grant      string `json:"watch_grant"`
			Session    string `json:"session_id"`
			Connection string `json:"connection_id"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if c.ShouldBindJSON(&input) != nil {
			apiresp.BadParam(c, "请提供观看凭证或观看会话编号及设备连接编号")
			return
		}
		lease, err := service.Lease(c.Request.Context(), device, input.Connection, input.Session, input.Grant)
		if err != nil {
			writeWatchError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		apiresp.OK(c, lease)
	})
	r.POST("/v1/device/watch/ended", func(c *gin.Context) {
		device, ok := deviceIdentity(c, secret)
		if !ok {
			return
		}
		var input struct {
			Session    string `json:"session_id"`
			Connection string `json:"connection_id"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if c.ShouldBindJSON(&input) != nil {
			apiresp.BadParam(c, "请提供设备连接编号")
			return
		}
		if err := service.Finish(c.Request.Context(), device, input.Connection, input.Session); err != nil {
			writeWatchError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		apiresp.OK(c, nil)
	})
}

func writeWatchError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, devicewatch.ErrDenied):
		apiresp.Fail(c, http.StatusForbidden, 40300, "当前观看权限已失效")
	case errors.Is(err, devicewatch.ErrInvalid):
		apiresp.BadParam(c, "观看会话或连接编号无效")
	default:
		apiresp.Internal(c, "暂时无法核验观看权限")
	}
}

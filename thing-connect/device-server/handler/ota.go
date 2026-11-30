package handler

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/ota"
)

func otaBody(c *gin.Context, req any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(req); err != nil || dec.Decode(new(any)) != io.EOF {
		apiresp.BadParam(c, "请检查请求字段和正文大小")
		return false
	}
	return true
}

func otaResult(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		apiresp.OK(c, data)
	case errors.Is(err, ota.ErrInvalid):
		apiresp.BadParam(c, ota.ErrInvalid.Error())
	case errors.Is(err, ota.ErrUnbound):
		apiresp.Fail(c, 410, 6006, ota.ErrUnbound.Error())
	case errors.Is(err, ota.ErrOffline):
		apiresp.Fail(c, 409, 6002, ota.ErrOffline.Error())
	case errors.Is(err, ota.ErrTimeout):
		apiresp.Fail(c, 504, 5001, ota.ErrTimeout.Error())
	default:
		apiresp.FromError(c, err)
	}
}

func RegisterOTA(r *gin.Engine, s *ota.Service, secret, key string) {
	r.POST("/v1/device/ota/check", func(c *gin.Context) {
		id, ok := deviceIdentity(c, secret)
		if !ok {
			return
		}
		var req ota.CheckInput
		if !otaBody(c, &req, 8192) {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		result, err := s.Check(ctx, id, req)
		otaResult(c, result, err)
	})
	r.POST("/v1/device/ota/status", func(c *gin.Context) {
		id, ok := deviceIdentity(c, secret)
		if !ok {
			return
		}
		var req ota.StatusReport
		if !otaBody(c, &req, 4096) {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		otaResult(c, nil, s.Report(ctx, id, req))
	})
	r.POST("/v1/internal/ota/notify-check", func(c *gin.Context) {
		if key == "" || subtle.ConstantTimeCompare([]byte(key), []byte(c.GetHeader("X-Internal-Key"))) != 1 {
			apiresp.Fail(c, 403, 40301, "内部凭证无效")
			return
		}
		var req struct {
			ID string `json:"device_id"`
		}
		if !otaBody(c, &req, 4096) {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		otaResult(c, nil, s.Notify(ctx, req.ID))
	})
}

package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/playercontrols"
)

func RegisterPlayerControls(r *gin.Engine, userAuth gin.HandlerFunc, svc *playercontrols.Service) {
	r.PUT("/v1/user/device/player-controls", userAuth, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var input struct {
			Device   string          `json:"device_id"`
			Controls json.RawMessage `json:"controls"`
			Reset    json.RawMessage `json:"reset"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(input.Device) == "" || len(input.Device) > 64 || input.Reset != nil && string(input.Reset) != "true" {
			apiresp.BadParam(c, "请提供有效的设备编号和控制配置")
			return
		}
		view, err := svc.Save(c.Request.Context(), input.Device, currentUserID(c), input.Controls, input.Reset != nil)
		switch {
		case errors.Is(err, playercontrols.ErrDenied):
			apiresp.Fail(c, http.StatusForbidden, 40300, playercontrols.ErrDenied.Error())
		case errors.Is(err, playercontrols.ErrInvalid):
			apiresp.BadParam(c, playercontrols.ErrInvalid.Error())
		case err != nil:
			apiresp.Internal(c, "暂时无法保存控制配置，请稍后重试")
		default:
			apiresp.OK(c, view)
		}
	})
}

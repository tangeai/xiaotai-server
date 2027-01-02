package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/playercontrols"
	"thing-connect/internal/userauth"
)

type controlsRequest struct {
	device   string
	controls json.RawMessage
	reset    bool
}

// Decode exact member names once. Struct decoding folds case and silently
// overwrites duplicate members, including conflicting reset requests.
func (r *controlsRequest) decode(body io.Reader) bool {
	raw, err := io.ReadAll(body)
	if err != nil || !utf8.Valid(raw) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return false
		}
		seen[key] = true
		switch key {
		case "device_id":
			if dec.Decode(&r.device) != nil || strings.IndexFunc(r.device, unicode.IsControl) >= 0 {
				return false
			}
			r.device = strings.TrimSpace(r.device)
			if r.device == "" || len(r.device) > 64 {
				return false
			}
		case "controls":
			if dec.Decode(&r.controls) != nil {
				return false
			}
		case "reset":
			if dec.Decode(&r.reset) != nil || !r.reset {
				return false
			}
		default:
			return false
		}
	}
	_, err = dec.Token()
	return err == nil && dec.Decode(new(any)) == io.EOF && seen["device_id"]
}

func RegisterPlayerControls(r *gin.Engine, userAuth gin.HandlerFunc, svc *playercontrols.Service) {
	r.PUT("/v1/user/device/player-controls", userAuth, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		var input controlsRequest
		if !input.decode(http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024)) {
			apiresp.BadParam(c, "请提供有效的设备编号和控制配置")
			return
		}
		view, err := svc.Save(c.Request.Context(), input.device, userauth.UserID(c), input.controls, input.reset)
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

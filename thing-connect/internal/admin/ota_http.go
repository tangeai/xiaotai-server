package admin

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/ota"
)

func (s *HTTPServer) SetOTA(service *OTAService, files *OTAFiles) {
	s.ota = service
	s.otaFiles = files
}

func (s *HTTPServer) registerOTA(g *gin.RouterGroup) {
	g.GET("/ota/releases", s.Require("ota.read"), s.otaList(false))
	g.GET("/ota/devices", s.Require("ota.read"), s.otaList(true))
	g.POST("/ota/releases", s.Require("ota.write"), s.saveFirmware)
	g.PUT("/ota/releases/:id", s.Require("ota.write"), s.saveFirmware)
	g.POST("/ota/releases/:id/status", s.Require("ota.publish"), s.firmwareStatus)
	g.DELETE("/ota/releases/:id", s.Require("ota.write"), s.deleteFirmware)
	g.GET("/ota/upload-capability", s.Require("ota.read"), func(c *gin.Context) {
		b := s.otaFiles.current.Load()
		identity, _ := identityFromContext(c)
		apiresp.OK(c, gin.H{"can_write": s.access.Enforce(identity.UserID, "ota.write"), "can_publish": s.access.Enforce(identity.UserID, "ota.publish"), "enabled": b.cfg.Enabled, "max_file_bytes": b.cfg.Max, "revision": b.revision})
	})
	g.POST("/ota/files/authorize", s.Require("ota.write"), s.authorizeFirmware)
	g.POST("/ota/files", s.Require("ota.write"), s.uploadFirmware)
	g.POST("/ota/devices/:device_id/notify-check", s.Require("ota.publish"), s.notifyFirmware)
}

func otaReply(c *gin.Context, data any, err error) {
	switch {
	case err == nil:
		apiresp.OK(c, data)
	case errors.Is(err, ota.ErrInvalid):
		apiresp.BadParam(c, "请检查固件字段、版本、文件大小及操作理由")
	case errors.Is(err, ErrOTAStorageDisabled):
		apiresp.BadParam(c, ErrOTAStorageDisabled.Error())
	case errors.Is(err, ErrOTAFamilyRollout):
		apiresp.Fail(c, 409, 40902, ErrOTAFamilyRollout.Error())
	case errors.Is(err, errFirmwareKeyInUse):
		apiresp.Fail(c, 409, 40901, errFirmwareKeyInUse.Error())
	case errors.Is(err, ErrConflict):
		apiresp.Fail(c, 409, 40901, "请刷新后核对版本、发布状态及灰度白名单")
	case errors.Is(err, ota.ErrOffline):
		apiresp.Fail(c, 409, 6002, "设备离线")
	case errors.Is(err, ota.ErrUnbound):
		apiresp.Fail(c, 410, 6006, "设备已解绑")
	case errors.Is(err, ota.ErrTimeout):
		apiresp.Fail(c, 504, 5001, "设备确认超时")
	default:
		apiresp.Internal(c, "固件操作失败，请稍后重试")
	}
}

func (s *HTTPServer) otaList(devices bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
		q := OTAFilter{Board: c.Query("board_model"), Chip: c.Query("chip_model"), Status: c.Query("publish_status"), Page: page, Size: size}
		var items any
		var total int
		var err error
		if devices {
			q.Status = c.Query("status")
		}
		if devices {
			items, total, err = s.ota.Devices(c.Request.Context(), q)
		} else {
			items, total, err = s.ota.Releases(c.Request.Context(), q)
		}
		otaReply(c, gin.H{"items": items, "total": total, "page": page, "page_size": size}, err)
	}
}

func (s *HTTPServer) saveFirmware(c *gin.Context) {
	var q struct {
		Release ota.Release `json:"release"`
		Reason  string      `json:"reason"`
		Rev     int64       `json:"expected_revision"`
	}
	q.Release.BuildNumber = 1
	if c.ShouldBindJSON(&q) != nil {
		otaReply(c, nil, ota.ErrInvalid)
		return
	}
	r, err := s.ota.Save(c.Request.Context(), c.Param("id"), q.Release, q.Rev, boardMeta(c, q.Reason))
	otaReply(c, r, err)
}

func (s *HTTPServer) firmwareStatus(c *gin.Context) {
	var q boardStatusRequest
	if c.ShouldBindJSON(&q) != nil {
		otaReply(c, nil, ota.ErrInvalid)
		return
	}
	otaReply(c, nil, s.ota.Status(c.Request.Context(), c.Param("id"), q.Status, q.ExpectedRevision, boardMeta(c, q.Reason)))
}

func (s *HTTPServer) deleteFirmware(c *gin.Context) {
	var q boardDeleteRequest
	if c.ShouldBindJSON(&q) != nil {
		otaReply(c, nil, ota.ErrInvalid)
		return
	}
	otaReply(c, nil, s.ota.Delete(c.Request.Context(), c.Param("id"), q.ExpectedRevision, boardMeta(c, q.Reason)))
}

func (s *HTTPServer) notifyFirmware(c *gin.Context) {
	var q struct {
		Reason string `json:"reason"`
	}
	if c.ShouldBindJSON(&q) != nil {
		otaReply(c, nil, ota.ErrInvalid)
		return
	}
	otaReply(c, nil, s.ota.Notify(c.Request.Context(), c.Param("device_id"), boardMeta(c, q.Reason)))
}

func (s *HTTPServer) uploadFirmware(c *gin.Context) {
	b := s.otaFiles.current.Load()
	if !b.cfg.Enabled {
		otaReply(c, nil, ErrOTAStorageDisabled)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, b.cfg.Max+(64<<10))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		otaReply(c, nil, ota.ErrInvalid)
		return
	}
	defer func() {
		if err := c.Request.MultipartForm.RemoveAll(); err != nil {
			slog.WarnContext(c.Request.Context(), "clean up temporary firmware upload", "err", err)
		}
	}()
	file, h, err := c.Request.FormFile("file")
	if err != nil {
		otaReply(c, nil, ota.ErrInvalid)
		return
	}
	defer file.Close()
	r, err := s.ota.Upload(c.Request.Context(), b, h.Filename, file, boardMeta(c, c.PostForm("reason")))
	otaReply(c, r, err)
}

func (s *HTTPServer) authorizeFirmware(c *gin.Context) {
	var q struct {
		Name   string `json:"name"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
		Reason string `json:"reason"`
	}
	if c.ShouldBindJSON(&q) != nil {
		otaReply(c, nil, ota.ErrInvalid)
		return
	}
	form, err := s.ota.authorizeUpload(c.Request.Context(), s.otaFiles.current.Load(), q.Name, q.Size, q.SHA256, boardMeta(c, q.Reason))
	otaReply(c, form, err)
}

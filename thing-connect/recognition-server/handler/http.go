// Package handler provides authenticated unified recognition HTTP transport.
package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/devicecard"
	"thing-connect/internal/objstore"
	r "thing-connect/internal/recognition"
)

type Service interface {
	Cards(context.Context, r.Actor, []devicecard.Device) ([]r.Card, error)
	State(context.Context, r.Actor, string) (r.State, error)
	Types(context.Context) ([]r.Scheme, error)
	SetSelection(context.Context, r.Actor, string, bool, []r.Binding, int64) (r.State, error)
	Negotiate(context.Context, r.Actor, string, r.NegotiateRequest) (r.NegotiateResponse, error)
	Submit(context.Context, r.Actor, string, r.Request) (r.Task, bool, error)
	SubmitLongAudio(context.Context, r.Actor, string, r.LongUploadRequest) (r.Task, bool, error)
	SubmitImageBatch(context.Context, r.Actor, string, r.ImageBatchRequest) (r.Task, bool, error)
	Get(context.Context, r.Actor, string, string) (r.Task, error)
	List(context.Context, r.Actor, string, int64) ([]r.Task, error)
	Audio(context.Context, r.Actor, string, string, string) ([]byte, error)
	DeviceSegments(context.Context, r.Actor, string, string, int) ([]r.TranscriptSegment, error)
	UserRecords(context.Context, r.Actor, r.RecordFilter) ([]r.Task, error)
	UserRecordDetail(context.Context, r.Actor, string) (r.RecordDetail, error)
	UserRecordSegments(context.Context, r.Actor, string, int) ([]r.TranscriptSegment, error)
	UserRecordMediaURL(context.Context, r.Actor, string, int64, string) (r.MediaURLResult, error)
	UserRecordExport(context.Context, r.Actor, string, string) (r.ExportDocument, error)
}

func Register(engine *gin.Engine, secret string, s Service) {
	g := engine.Group("/v1/recognition", func(c *gin.Context) {
		h := c.GetHeader("Authorization")
		if !strings.HasPrefix(h, "Bearer ") {
			apiresp.Unauthorized(c)
			c.Abort()
			return
		}
		t, e := jwt.Parse(strings.TrimPrefix(h, "Bearer "), func(*jwt.Token) (any, error) { return []byte(secret), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
		if e != nil || !t.Valid {
			apiresp.Unauthorized(c)
			c.Abort()
			return
		}
		claims, ok := t.Claims.(jwt.MapClaims)
		if !ok {
			apiresp.Unauthorized(c)
			c.Abort()
			return
		}
		device, _ := claims["device_id"].(string)
		uid, _ := claims["user_id"].(float64)
		if strings.HasPrefix(device, "tmp_") || (device == "" && uid <= 0) || device != "" && uid > 0 {
			apiresp.Unauthorized(c)
			c.Abort()
			return
		}
		c.Set("actor", r.Actor{DeviceID: device, UserID: int64(uid)})
		c.Header("Cache-Control", "no-store")
	})
	actor := func(c *gin.Context) r.Actor { return c.MustGet("actor").(r.Actor) }

	g.POST("/devices/summaries", func(c *gin.Context) {
		devices, ok := devicecard.Decode(c.Writer, c.Request)
		if !ok {
			apiresp.Fail(c, 400, 40000, "请提供 1 至 50 台不同设备及有效的分享编号")
			return
		}
		v, e := s.Cards(c.Request.Context(), actor(c), devices)
		write(c, v, e)
	})
	// Device config & capability negotiation
	g.GET("/config", func(c *gin.Context) {
		a := actor(c)
		v, e := s.State(c.Request.Context(), a, a.DeviceID)
		write(c, v, e)
	})
	g.POST("/device/negotiate", func(c *gin.Context) {
		a := actor(c)
		if a.DeviceID == "" {
			write(c, nil, r.ErrForbidden)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
		dec := json.NewDecoder(c.Request.Body)
		dec.DisallowUnknownFields()
		var req r.NegotiateRequest
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			write(c, nil, r.ErrInvalid)
			return
		}
		v, e := s.Negotiate(c.Request.Context(), a, a.DeviceID, req)
		write(c, v, e)
	})

	// User catalog & device policy management
	g.GET("/types", func(c *gin.Context) {
		if actor(c).UserID <= 0 {
			write(c, nil, r.ErrForbidden)
			return
		}
		v, e := s.Types(c.Request.Context())
		write(c, v, e)
	})
	g.GET("/devices/:device_id/config", func(c *gin.Context) {
		if actor(c).UserID <= 0 {
			write(c, nil, r.ErrForbidden)
			return
		}
		v, e := s.State(c.Request.Context(), actor(c), c.Param("device_id"))
		write(c, v, e)
	})
	g.PUT("/devices/:device_id/config", func(c *gin.Context) {
		var v struct {
			Enabled  *bool       `json:"enabled"`
			Schemes  []r.Binding `json:"schemes"`
			Revision *int64      `json:"expected_revision"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
		if c.ShouldBindJSON(&v) != nil || v.Enabled == nil || v.Revision == nil {
			write(c, nil, r.ErrInvalid)
			return
		}
		out, e := s.SetSelection(c.Request.Context(), actor(c), c.Param("device_id"), *v.Enabled, v.Schemes, *v.Revision)
		write(c, out, e)
	})

	// Unified device upload: audio_direct (no scheme_id), audio_asr_llm (explicit
	// scheme_id) and image_batch_llm (media_type=image with one or more files).
	g.POST("/requests", func(c *gin.Context) {
		a := actor(c)
		if a.DeviceID == "" {
			write(c, nil, r.ErrForbidden)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, r.GatewayMaxUploadBytes)
		if e := c.Request.ParseMultipartForm(4 << 20); e != nil {
			var limit *http.MaxBytesError
			if errors.As(e, &limit) {
				c.JSON(http.StatusRequestEntityTooLarge, apiresp.JSON{Code: 40000, Msg: "上传文件超过大小上限"})
			} else {
				write(c, nil, r.ErrInvalid)
			}
			return
		}
		defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
		f := c.Request.MultipartForm.File["files"]
		rev, e := strconv.ParseInt(c.PostForm("config_revision"), 10, 64)
		if e != nil || len(c.Request.MultipartForm.File) != 1 {
			write(c, nil, r.ErrInvalid)
			return
		}
		if c.PostForm("media_type") == "image" {
			submitImages(c, s, a, f, rev)
			return
		}
		if len(f) != 1 {
			write(c, nil, r.ErrInvalid)
			return
		}
		sampleRate, channels := 0, 0
		for field, target := range map[string]*int{"sample_rate": &sampleRate, "channels": &channels} {
			if values, present := c.Request.MultipartForm.Value[field]; present {
				if len(values) != 1 {
					write(c, nil, r.ErrInvalid)
					return
				}
				n, err := strconv.Atoi(values[0])
				if err != nil || n <= 0 {
					write(c, nil, r.ErrInvalid)
					return
				}
				*target = n
			}
		}
		schemeID := strings.TrimSpace(c.PostForm("scheme_id"))
		if schemeID != "" {
			// Explicit scheme_id upload (audio_asr_llm).
			file, err := f[0].Open()
			if err != nil {
				write(c, nil, r.ErrInvalid)
				return
			}
			defer file.Close()
			tmp, err := os.CreateTemp("", "recognition-upload-*")
			if err != nil {
				write(c, nil, r.ErrUnavailable)
				return
			}
			defer func() {
				_ = tmp.Close()
				_ = os.Remove(tmp.Name())
			}()
			hasher := sha256.New()
			written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(file, r.MaxBatchMediaBytes+1))
			if err != nil {
				write(c, nil, r.ErrInvalid)
				return
			}
			if written > r.MaxBatchMediaBytes {
				write(c, nil, r.ErrTooLarge)
				return
			}
			v, fresh, err := s.SubmitLongAudio(c.Request.Context(), a, a.DeviceID, r.LongUploadRequest{
				ID:          c.PostForm("request_id"),
				Revision:    rev,
				SchemeID:    schemeID,
				MediaType:   c.PostForm("media_type"),
				AudioFormat: c.PostForm("audio_format"),
				Container:   c.PostForm("container"),
				SampleRate:  sampleRate,
				Channels:    channels,
				File:        tmp,
				FileBytes:   written,
				SHA256:      hex.EncodeToString(hasher.Sum(nil)),
			})
			if err != nil {
				write(c, nil, err)
				return
			}
			status := http.StatusOK
			if fresh {
				status = http.StatusAccepted
			}
			c.JSON(status, apiresp.JSON{Code: 200, Msg: "ok", Data: v})
			return
		}

		// Legacy audio_direct path (100% backward compatible).
		file, e := f[0].Open()
		if e != nil {
			write(c, nil, r.ErrInvalid)
			return
		}
		defer file.Close()
		b, e := io.ReadAll(io.LimitReader(file, r.DefaultDirectMaxBytes+1))
		if e != nil {
			write(c, nil, r.ErrInvalid)
			return
		}
		if int64(len(b)) > r.DefaultDirectMaxBytes {
			c.JSON(http.StatusRequestEntityTooLarge, apiresp.JSON{Code: 40000, Msg: "音频文件超过上传上限"})
			return
		}
		v, fresh, e := s.Submit(c.Request.Context(), a, a.DeviceID, r.Request{
			ID:          c.PostForm("request_id"),
			Revision:    rev,
			MediaType:   c.PostForm("media_type"),
			AudioFormat: c.PostForm("audio_format"),
			SampleRate:  sampleRate,
			Channels:    channels,
			Data:        b,
		})
		if e != nil {
			write(c, nil, e)
			return
		}
		status := http.StatusOK
		if fresh {
			status = http.StatusAccepted
		}
		c.JSON(status, apiresp.JSON{Code: 200, Msg: "ok", Data: v})
	})

	// Device request queries, segments & TTS audio download
	g.GET("/requests/:request_id", func(c *gin.Context) {
		a := actor(c)
		v, e := s.Get(c.Request.Context(), a, a.DeviceID, c.Param("request_id"))
		write(c, v, e)
	})
	g.GET("/requests", func(c *gin.Context) {
		cursor, err := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
		if err != nil || cursor < 0 {
			write(c, nil, r.ErrInvalid)
			return
		}
		a := actor(c)
		v, e := s.List(c.Request.Context(), a, a.DeviceID, cursor)
		var next any
		if len(v) == 50 {
			next = v[len(v)-1].Cursor
		}
		write(c, map[string]any{"items": v, "next_cursor": next}, e)
	})
	g.GET("/requests/:request_id/segments", func(c *gin.Context) {
		cursor, err := strconv.Atoi(c.DefaultQuery("cursor", "0"))
		if err != nil || cursor < 0 {
			write(c, nil, r.ErrInvalid)
			return
		}
		a := actor(c)
		segs, e := s.DeviceSegments(c.Request.Context(), a, a.DeviceID, c.Param("request_id"), cursor)
		var next any
		if len(segs) == 100 {
			next = segs[len(segs)-1].Seq
		}
		write(c, map[string]any{"items": segs, "next_cursor": next}, e)
	})
	g.GET("/requests/:request_id/audio/:item_id", func(c *gin.Context) {
		a := actor(c)
		b, e := s.Audio(c.Request.Context(), a, a.DeviceID, c.Param("request_id"), c.Param("item_id"))
		if e != nil {
			write(c, nil, e)
			return
		}
		c.Data(http.StatusOK, "audio/wav", b)
	})

	// Unified user-facing records, segments, presigned media URLs, and exports
	g.GET("/records", func(c *gin.Context) {
		a := actor(c)
		if a.UserID <= 0 {
			write(c, nil, r.ErrForbidden)
			return
		}
		filter, err := parseRecordFilter(c.Request.URL.RawQuery)
		if err != nil {
			write(c, nil, err)
			return
		}
		items, err := s.UserRecords(c.Request.Context(), a, filter)
		var next any
		if len(items) == 50 {
			next = items[len(items)-1].Cursor
		}
		write(c, map[string]any{"items": items, "next_cursor": next}, err)
	})
	g.GET("/records/:public_id", func(c *gin.Context) {
		a := actor(c)
		if a.UserID <= 0 {
			write(c, nil, r.ErrForbidden)
			return
		}
		detail, err := s.UserRecordDetail(c.Request.Context(), a, c.Param("public_id"))
		write(c, detail, err)
	})
	g.GET("/records/:public_id/segments", func(c *gin.Context) {
		a := actor(c)
		if a.UserID <= 0 {
			write(c, nil, r.ErrForbidden)
			return
		}
		cursor, err := strconv.Atoi(c.DefaultQuery("cursor", "0"))
		if err != nil || cursor < 0 {
			write(c, nil, r.ErrInvalid)
			return
		}
		segs, err := s.UserRecordSegments(c.Request.Context(), a, c.Param("public_id"), cursor)
		var next any
		if len(segs) == 100 {
			next = segs[len(segs)-1].Seq
		}
		write(c, map[string]any{"items": segs, "next_cursor": next}, err)
	})
	g.GET("/records/:public_id/media/:media_id/url", func(c *gin.Context) {
		a := actor(c)
		if a.UserID <= 0 {
			write(c, nil, r.ErrForbidden)
			return
		}
		mediaID, err := strconv.ParseInt(c.Param("media_id"), 10, 64)
		if err != nil || mediaID <= 0 {
			write(c, nil, r.ErrInvalid)
			return
		}
		disposition := c.DefaultQuery("disposition", "inline")
		res, err := s.UserRecordMediaURL(c.Request.Context(), a, c.Param("public_id"), mediaID, disposition)
		write(c, res, err)
	})
	g.GET("/records/:public_id/export", func(c *gin.Context) {
		a := actor(c)
		if a.UserID <= 0 {
			write(c, nil, r.ErrForbidden)
			return
		}
		format := c.DefaultQuery("format", "pdf")
		doc, err := s.UserRecordExport(c.Request.Context(), a, c.Param("public_id"), format)
		if err != nil {
			write(c, nil, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Disposition", objstore.AttachmentDisposition(doc.Filename))
		c.Data(http.StatusOK, doc.ContentType, doc.Data)
	})
}

// singleFormValue returns the only value of a multipart text field, or false
// when the field is repeated.
func singleFormValue(c *gin.Context, name string) (string, bool) {
	values := c.Request.MultipartForm.Value[name]
	switch len(values) {
	case 0:
		return "", true
	case 1:
		return values[0], true
	}
	return "", false
}

// submitImages streams every "files" part into its own temp file (hashing the
// raw bytes while copying), then hands the batch to the service. All temp files
// are removed before returning.
func submitImages(c *gin.Context, s Service, a r.Actor, parts []*multipart.FileHeader, rev int64) {
	if len(parts) < 1 || len(parts) > r.MaxImageBatchFiles {
		write(c, nil, r.ErrInvalid)
		return
	}
	fields := map[string]string{}
	for _, name := range []string{"request_id", "scheme_id", "question", "trigger"} {
		v, ok := singleFormValue(c, name)
		if !ok {
			write(c, nil, r.ErrInvalid)
			return
		}
		fields[name] = v
	}
	raws := make([]r.RawImage, 0, len(parts))
	defer func() {
		for _, raw := range raws {
			_ = raw.File.Close()
			_ = os.Remove(raw.File.Name())
		}
	}()
	var total int64
	for _, part := range parts {
		in, err := part.Open()
		if err != nil {
			write(c, nil, r.ErrInvalid)
			return
		}
		tmp, err := os.CreateTemp("", "recognition-upload-*")
		if err != nil {
			_ = in.Close()
			write(c, nil, r.ErrUnavailable)
			return
		}
		hasher := sha256.New()
		written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(in, r.MaxImageFileBytes+1))
		_ = in.Close()
		raws = append(raws, r.RawImage{File: tmp, Bytes: written, SHA256: hex.EncodeToString(hasher.Sum(nil))})
		if err != nil {
			write(c, nil, r.ErrInvalid)
			return
		}
		total += written
		if written > r.MaxImageFileBytes || total > r.MaxBatchMediaBytes {
			write(c, nil, r.ErrTooLarge)
			return
		}
		if written == 0 {
			write(c, nil, r.ErrInvalid)
			return
		}
	}
	v, fresh, err := s.SubmitImageBatch(c.Request.Context(), a, a.DeviceID, r.ImageBatchRequest{
		ID:       fields["request_id"],
		Revision: rev,
		SchemeID: strings.TrimSpace(fields["scheme_id"]),
		Question: fields["question"],
		Trigger:  fields["trigger"],
		Files:    raws,
	})
	if err != nil {
		write(c, nil, err)
		return
	}
	status := http.StatusOK
	if fresh {
		status = http.StatusAccepted
	}
	c.JSON(status, apiresp.JSON{Code: 200, Msg: "ok", Data: v})
}

func write(c *gin.Context, v any, e error) {
	if e == nil {
		apiresp.OK(c, v)
		return
	}
	status, code, msg := http.StatusInternalServerError, 50000, "识别服务处理失败，请稍后重试"
	switch {
	case errors.Is(e, r.ErrInvalid):
		status, code, msg = http.StatusBadRequest, 40000, "请检查上传内容的格式、大小、数量和识别配置"
	case errors.Is(e, r.ErrTooLarge):
		status, code, msg = http.StatusRequestEntityTooLarge, 40000, "上传文件超过大小上限"
	case errors.Is(e, r.ErrUnsupportedMedia):
		status, code, msg = http.StatusUnsupportedMediaType, 41500, "不支持的媒体格式，图片仅支持 JPEG、PNG、WebP"
	case errors.Is(e, r.ErrDamagedMedia):
		status, code, msg = http.StatusUnprocessableEntity, 42200, "媒体文件损坏、被截断或尺寸异常，请检查文件后重试"
	case errors.Is(e, r.ErrUnbound):
		status, code, msg = http.StatusGone, apiresp.CodeDevReset, "设备已解绑或重置，请重新绑定后使用"
	case errors.Is(e, r.ErrForbidden):
		status, code, msg = http.StatusForbidden, 40300, "无权访问该设备或资源"
	case errors.Is(e, r.ErrDisabled):
		status, code, msg = http.StatusConflict, 40901, "AI识别未开启，请在设备设置中开启"
	case errors.Is(e, r.ErrConflict):
		status, code, msg = http.StatusConflict, 40901, "配置或请求已变更，请刷新后重试"
	case errors.Is(e, r.ErrQuota):
		status, code, msg = http.StatusTooManyRequests, 429, "设备本月识别额度已用完"
	case errors.Is(e, r.ErrNotFound):
		status, code, msg = http.StatusNotFound, 40400, "识别结果或媒体资源不存在"
	case errors.Is(e, r.ErrStorageDisabled):
		status, code, msg = http.StatusServiceUnavailable, 50300, "请先配置 AI 识别私有对象存储"
	case errors.Is(e, r.ErrUnavailable):
		status, code, msg = http.StatusServiceUnavailable, 50300, "识别服务尚未就绪或模型未配置，请联系管理员"
	}
	c.JSON(status, apiresp.JSON{Code: code, Msg: msg})
}

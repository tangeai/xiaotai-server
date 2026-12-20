package admin

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"thing-connect/internal/apiresp"
	r "thing-connect/internal/recognition"
)

func (s *HTTPServer) SetRecognitionService(v *RecognitionService) { s.recognition = v }

func (s *HTTPServer) getRecognition(c *gin.Context) {
	v, e := s.recognition.State(c.Request.Context(), c.Param("device_id"))
	adminRecognitionResult(c, v, e)
}

func (s *HTTPServer) putRecognition(c *gin.Context) {
	var v struct {
		Allowed             *bool  `json:"allowed"`
		Limit               *int64 `json:"monthly_limit"`
		MonthlyAudioSeconds *int64 `json:"monthly_audio_seconds"`
		MonthlyImageLimit   *int64 `json:"monthly_image_limit"`
		Revision            *int64 `json:"expected_revision"`
		Reason              string `json:"reason"`
	}
	if c.ShouldBindJSON(&v) != nil || v.Allowed == nil || v.Limit == nil || v.Revision == nil {
		adminRecognitionResult(c, nil, r.ErrInvalid)
		return
	}
	out, e := s.recognition.Update(c.Request.Context(), c.Param("device_id"), *v.Allowed, *v.Limit, v.MonthlyAudioSeconds, v.MonthlyImageLimit, *v.Revision, boardMeta(c, v.Reason))
	adminRecognitionResult(c, out, e)
}

func (s *HTTPServer) recognitionSchemes(c *gin.Context) {
	v, e := s.recognition.Schemes(c.Request.Context())
	adminRecognitionResult(c, v, e)
}

func (s *HTTPServer) recognitionSave(c *gin.Context) {
	var v struct {
		Scheme   r.Scheme `json:"scheme"`
		Revision *int64   `json:"expected_revision"`
		Reason   string   `json:"reason"`
		Action   string   `json:"action"`
	}
	if c.ShouldBindJSON(&v) != nil || v.Revision == nil {
		adminRecognitionResult(c, nil, r.ErrInvalid)
		return
	}
	out, e := s.recognition.SaveScheme(c.Request.Context(), v.Scheme, v.Action, *v.Revision, boardMeta(c, v.Reason))
	adminRecognitionResult(c, out, e)
}

func (s *HTTPServer) recognitionRecords(c *gin.Context) {
	filter, err := parseAdminRecognitionFilter(c.Request.URL.RawQuery)
	if err != nil {
		adminRecognitionResult(c, nil, err)
		return
	}
	v, e := s.recognition.Records(c.Request.Context(), filter)
	adminRecognitionResult(c, v, e)
}

func (s *HTTPServer) recognitionReprocess(c *gin.Context) {
	taskID, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || taskID <= 0 {
		adminRecognitionResult(c, nil, r.ErrInvalid)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		adminRecognitionResult(c, nil, r.ErrInvalid)
		return
	}
	v, e := s.recognition.ReprocessRecord(c.Request.Context(), taskID, boardMeta(c, body.Reason))
	adminRecognitionResult(c, v, e)
}

const (
	defaultAdminMediaURLWindow = time.Minute
	defaultAdminMediaURLMax    = int64(60)
)

// adminMediaRateLimitScript atomically increments the per-admin counter and
// ensures a finite millisecond TTL is always attached (even if a pre-existing
// key somehow lacked expiry), preventing permanent lockouts on partial failures.
var adminMediaRateLimitScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 or redis.call('PTTL', KEYS[1]) < 0 then
	redis.call('PEXPIRE', KEYS[1], tonumber(ARGV[1]))
end
return count
`)

func (s *HTTPServer) allowAdminMediaURL(c *gin.Context, actorID int64) bool {
	s.mediaLimitMu.Lock()
	window := s.mediaLimitWindow
	maxReq := s.mediaLimitMax
	s.mediaLimitMu.Unlock()
	if window <= 0 {
		window = defaultAdminMediaURLWindow
	}
	if maxReq <= 0 {
		maxReq = defaultAdminMediaURLMax
	}
	subject := strconv.FormatInt(actorID, 10)
	if actorID <= 0 {
		subject = "ip:" + strings.TrimSpace(c.ClientIP())
	}
	if s.redis != nil {
		key := "thingconnect:admin:rec-media-limit:" + subject
		windowMS := window.Milliseconds()
		if windowMS <= 0 {
			windowMS = 1
		}
		count, err := adminMediaRateLimitScript.Run(c.Request.Context(), s.redis, []string{key}, windowMS).Int64()
		if err == nil {
			return count <= maxReq
		}
	}
	now := time.Now()
	s.mediaLimitMu.Lock()
	defer s.mediaLimitMu.Unlock()
	if s.mediaLimitBuckets == nil {
		s.mediaLimitBuckets = map[string]mediaRateBucket{}
	}
	b := s.mediaLimitBuckets[subject]
	if b.windowStart.IsZero() || now.Sub(b.windowStart) >= window {
		b = mediaRateBucket{windowStart: now, count: 0}
	}
	b.count++
	s.mediaLimitBuckets[subject] = b
	return b.count <= maxReq
}

func (s *HTTPServer) recognitionRecordMediaURL(c *gin.Context) {
	taskID, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	mediaID, merr := strconv.ParseInt(strings.TrimSpace(c.Param("media_id")), 10, 64)
	if err != nil || merr != nil || taskID <= 0 || mediaID <= 0 {
		adminRecognitionResult(c, nil, r.ErrInvalid)
		return
	}
	meta := boardMeta(c, "管理后台查看非主绑隐私识图原图")
	if !s.allowAdminMediaURL(c, meta.Actor.UserID) {
		c.JSON(http.StatusTooManyRequests, apiresp.JSON{Code: 429, Msg: "查看识图原图过于频繁，请稍后重试"})
		return
	}
	v, e := s.recognition.RecordMediaURL(c.Request.Context(), taskID, mediaID, meta)
	if e == nil {
		c.Header("Cache-Control", "no-store")
	}
	adminRecognitionResult(c, v, e)
}

func parseAdminRecognitionFilter(rawQuery string) (RecognitionRecordFilter, error) {
	var f RecognitionRecordFilter
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return f, r.ErrInvalid
	}
	for _, k := range []string{"device_id", "user_id", "pipeline", "scheme_id", "status", "cursor"} {
		if len(q[k]) > 1 {
			return f, r.ErrInvalid
		}
	}
	f.DeviceID = strings.TrimSpace(q.Get("device_id"))
	f.Pipeline = strings.TrimSpace(q.Get("pipeline"))
	f.SchemeID = strings.TrimSpace(q.Get("scheme_id"))
	f.Status = strings.TrimSpace(q.Get("status"))
	if raw := strings.TrimSpace(q.Get("user_id")); raw != "" {
		uid, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || uid <= 0 {
			return f, r.ErrInvalid
		}
		f.UserID = uid
	}
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		cur, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || cur < 0 {
			return f, r.ErrInvalid
		}
		f.Cursor = cur
	}
	return f, nil
}

func adminRecognitionResult(c *gin.Context, v any, e error) {
	switch {
	case e == nil:
		apiresp.OK(c, v)
	case errors.Is(e, ErrRecognitionStorageRequired):
		apiresp.BadParam(c, e.Error())
	case errors.Is(e, r.ErrStorageDisabled):
		c.JSON(503, apiresp.JSON{Code: 50300, Msg: "AI 识别私有对象存储未启用，暂无法预览图片"})
	case errors.Is(e, r.ErrForbidden):
		c.JSON(403, apiresp.JSON{Code: 40300, Msg: "主绑隐私记录不允许在管理后台预览图片"})
	case errors.Is(e, r.ErrMediaUnavailable):
		c.JSON(409, apiresp.JSON{Code: 40901, Msg: e.Error()})
	case errors.Is(e, r.ErrInvalid):
		apiresp.BadParam(c, "请检查名称、场景、提示词、模型、输出模板、限制和修改原因")
	case errors.Is(e, ErrNotFound), errors.Is(e, r.ErrNotFound):
		c.JSON(404, apiresp.JSON{Code: 40400, Msg: "设备、识别记录或识别类型不存在"})
	case errors.Is(e, ErrConflict), errors.Is(e, r.ErrConflict):
		c.JSON(409, apiresp.JSON{Code: 40901, Msg: "配置或记录状态冲突，请确认识别类型已启用且记录未在处理中"})
	default:
		apiresp.Internal(c, "读取或保存识别配置失败")
	}
}

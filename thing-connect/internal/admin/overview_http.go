package admin

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/tz"
)

type OverviewQueries interface {
	AdmitRefresh(context.Context, int64, string, time.Time, time.Time) RefreshDecision
	Summary(context.Context, bool) (OverviewSummary, error)
	Weekly(context.Context, time.Time, time.Time, bool) (WeeklyOverview, error)
	Geo(context.Context, time.Time, time.Time, bool) (map[string]GeoStats, error)
}

func (s *HTTPServer) SetOverview(v OverviewQueries) { s.overview = v }

func (s *HTTPServer) SetExternalDataStatus(status func() ExternalDataStatus) { s.externalData = status }

func overviewDates(c *gin.Context, weekly bool) (time.Time, time.Time, bool) {
	a, hasA := c.GetQuery("start_date")
	b, hasB := c.GetQuery("end_date")
	if weekly && !hasA && !hasB {
		now := time.Now().In(tz.Beijing)
		return tz.StartOfBeijingWeek(now).AddDate(0, 0, -49), tz.StartOfBeijingDay(now).AddDate(0, 0, 1), true
	}
	start, e1 := time.ParseInLocation(time.DateOnly, a, tz.Beijing)
	last, e2 := time.ParseInLocation(time.DateOnly, b, tz.Beijing)
	end := last.AddDate(0, 0, 1)
	return start, end, e1 == nil && e2 == nil && start.Year() > 1000 && end.Year() < 10000 && end.After(start) && end.Sub(start) <= 366*24*time.Hour
}

func (s *HTTPServer) overviewHandler(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		refresh := c.DefaultQuery("refresh", "0")
		if refresh != "0" && refresh != "1" {
			apiresp.BadParam(c, "refresh 仅支持 0 或 1")
			return
		}
		var start, end time.Time
		if kind == "geo" {
			switch c.DefaultQuery("scope", "all") {
			case "all":
			case "range":
			default:
				apiresp.BadParam(c, "请选择全部或指定日期范围")
				return
			}
		}
		if kind == "weekly" || kind == "geo" && c.Query("scope") == "range" {
			var ok bool
			start, end, ok = overviewDates(c, kind == "weekly")
			if !ok {
				apiresp.BadParam(c, "请按 YYYY-MM-DD 输入起止日期，起始日不能晚于结束日，最多 366 天")
				return
			}
		}
		if s.overview == nil {
			apiresp.Internal(c, "概览服务未配置")
			return
		}
		ctx := c.Request.Context()
		force := refresh == "1"
		cooldown := false
		if force {
			identity, _ := identityFromContext(c)
			switch s.overview.AdmitRefresh(ctx, identity.UserID, kind, start, end) {
			case RefreshLimited:
				apiresp.Fail(c, 429, apiresp.CodeRateLimit, "刷新过于频繁，请稍后重试")
				return
			case RefreshCooldown:
				force = false
				cooldown = true
			}
		}
		var data any
		var err error
		switch kind {
		case "summary":
			data, err = s.overview.Summary(ctx, force)
		case "weekly":
			data, err = s.overview.Weekly(ctx, start, end, force)
		case "geo":
			var buckets map[string]GeoStats
			buckets, err = s.overview.Geo(ctx, start, end, force)
			if err == nil {
				status := ExternalDataStatus{IPDB: IPDBStatus{Source: "none", LoadedFiles: []string{}}, Geo: GeoStatus{Source: "none"}}
				if s.externalData != nil {
					status = s.externalData()
				}
				data = gin.H{"users": buckets["users"], "devices": buckets["devices"], "external_data": status}
			}
		}
		if err != nil {
			slog.WarnContext(ctx, "读取概览统计失败", "kind", kind, "negative_cache", errors.Is(err, ErrOverviewTemporarilyUnavailable))
			apiresp.Internal(c, "读取概览统计失败")
			return
		}
		if cooldown {
			c.Header("X-Overview-Cache", "cooldown")
		}
		apiresp.OK(c, data)
	}
}

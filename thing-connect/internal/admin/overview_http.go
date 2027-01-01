package admin

import (
	"context"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"thing-connect/internal/apiresp"
)

type OverviewQueries interface {
	Summary(context.Context, bool) (OverviewSummary, error)
	Weekly(context.Context, time.Time, time.Time, bool) (WeeklyOverview, error)
	Geo(context.Context, time.Time, time.Time, bool) (map[string]GeoStats, error)
}

func (s *HTTPServer) SetOverview(v OverviewQueries) { s.overview = v }

func overviewDates(c *gin.Context, weekly bool) (time.Time, time.Time, bool) {
	a, hasA := c.GetQuery("start_date")
	b, hasB := c.GetQuery("end_date")
	if weekly && !hasA && !hasB {
		now := time.Now().In(beijing)
		return monday(now).AddDate(0, 0, -49), time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, beijing), true
	}
	start, e1 := time.ParseInLocation(time.DateOnly, a, beijing)
	last, e2 := time.ParseInLocation(time.DateOnly, b, beijing)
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
		var data any
		var err error
		switch kind {
		case "summary":
			data, err = s.overview.Summary(ctx, refresh == "1")
		case "weekly":
			data, err = s.overview.Weekly(ctx, start, end, refresh == "1")
		case "geo":
			data, err = s.overview.Geo(ctx, start, end, refresh == "1")
		}
		if err != nil {
			slog.ErrorContext(ctx, "读取概览统计失败", "kind", kind, "err", err)
			apiresp.Internal(c, "读取概览统计失败")
			return
		}
		apiresp.OK(c, data)
	}
}

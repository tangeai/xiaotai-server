package admin

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"thing-connect/internal/apiresp"
	"thing-connect/internal/smslog"
)

type SMSLogEntry struct {
	ID            int64         `db:"id" json:"id"`
	RequestedAtMS int64         `db:"requested_at_ms" json:"requested_at_ms"`
	PhoneMask     string        `db:"phone_mask" json:"phone_mask"`
	Purpose       string        `db:"purpose" json:"purpose"`
	Status        smslog.Status `db:"status" json:"status"`
	Reason        string        `db:"reason" json:"reason"`
}

type SMSLogs interface {
	List(ctx context.Context, startMS, endMS int64, limit, offset int) ([]SMSLogEntry, int, error)
}

var smsLogZone = time.FixedZone("Asia/Shanghai", 8*60*60)

func smsLogDay(day string, now time.Time) (time.Time, error) {
	const layout = "2006-01-02"
	if day == "" {
		day = now.In(smsLogZone).Format(layout)
	}
	return time.ParseInLocation(layout, day, smsLogZone)
}

func (s *HTTPServer) SetSMSLogs(logs SMSLogs) { s.smsLogs = logs }

func (s *HTTPServer) listSMSLogs(c *gin.Context) {
	day, err := smsLogDay(c.Query("date"), time.Now())
	page, size := pageParams(c)
	if err != nil || page > math.MaxInt/size {
		apiresp.BadParam(c, "请输入有效的日期和页码")
		return
	}
	c.Header("Cache-Control", "no-store")
	if s.smsLogs == nil {
		c.JSON(http.StatusServiceUnavailable, apiresp.JSON{Code: 503, Msg: "短信发送清单暂不可用，请稍后重试"})
		return
	}
	rows, total, err := s.smsLogs.List(c.Request.Context(), day.UnixMilli(), day.AddDate(0, 0, 1).UnixMilli(), size, (page-1)*size)
	if err != nil {
		apiresp.Internal(c, "短信发送清单查询失败")
		return
	}
	apiresp.OK(c, pageResult{Items: rows, Total: total, Page: page, PageSize: size})
}

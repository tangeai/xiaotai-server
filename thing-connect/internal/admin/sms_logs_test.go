package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"thing-connect/internal/smslog"
)

type smsLogsStub func(context.Context, int64, int64, int, int) ([]SMSLogEntry, int, error)

func (f smsLogsStub) List(ctx context.Context, start, end int64, limit, offset int) ([]SMSLogEntry, int, error) {
	return f(ctx, start, end, limit, offset)
}

func TestSMSLogDayAndPagination(t *testing.T) {
	day, err := smsLogDay("", time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC))
	if err != nil || day.UTC() != time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC) {
		t.Fatalf("default day should use Shanghai midnight: %s, %v", day, err)
	}
	calls := 0
	s := &HTTPServer{smsLogs: smsLogsStub(func(_ context.Context, start, end int64, limit, offset int) ([]SMSLogEntry, int, error) {
		calls++
		if start != day.UnixMilli() || end != day.AddDate(0, 0, 1).UnixMilli() || limit != 20 || offset != 20 {
			t.Fatalf("unexpected day or pagination: %d %d %d %d", start, end, limit, offset)
		}
		return []SMSLogEntry{{ID: 9, RequestedAtMS: start, PhoneMask: "199****0123", Purpose: "registration", Status: smslog.Accepted}}, 21, nil
	})}
	router := gin.New()
	router.GET("/sms-logs", s.listSMSLogs)
	for _, tc := range []struct {
		query string
		code  int
		body  string
	}{
		{"date=2026-12-08&page=2", 200, `"phone_mask":"199****0123"`},
		{"date=2026-02-31", 400, `"code":40000`},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/sms-logs?"+tc.query, nil))
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.body) {
			t.Fatalf("unexpected status or response for %s: %d %s", tc.query, w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("SMS store called %d times, want 1", calls)
	}
}

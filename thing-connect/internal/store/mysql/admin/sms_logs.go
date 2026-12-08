package adminmysql

import (
	"context"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/admin"
)

type SMSLogs struct{ db *sqlx.DB }

func NewSMSLogs(db *sqlx.DB) *SMSLogs { return &SMSLogs{db: db} }

func (s *SMSLogs) List(ctx context.Context, startMS, endMS int64, limit, offset int) ([]admin.SMSLogEntry, int, error) {
	const day = " FROM sms_delivery_log WHERE requested_at_ms>=? AND requested_at_ms<?"
	var total int
	if err := s.db.GetContext(ctx, &total, "SELECT COUNT(*)"+day, startMS, endMS); err != nil {
		return nil, 0, err
	}
	rows := make([]admin.SMSLogEntry, 0)
	err := s.db.SelectContext(ctx, &rows, `SELECT id,requested_at_ms,phone_mask,purpose,status,reason`+day+
		` ORDER BY requested_at_ms DESC,id DESC LIMIT ? OFFSET ?`, startMS, endMS, limit, offset)
	return rows, total, err
}

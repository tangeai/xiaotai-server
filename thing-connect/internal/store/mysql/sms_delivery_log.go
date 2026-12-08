package mysql

import (
	"context"
	"time"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/service"
	"thing-connect/internal/smslog"
)

type SMSDeliveryLog struct{ db *sqlx.DB }

func NewSMSDeliveryLog(db *sqlx.DB) *SMSDeliveryLog { return &SMSDeliveryLog{db: db} }

func (s *SMSDeliveryLog) Start(ctx context.Context, phoneMask string, purpose service.PhoneCodePurpose) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO sms_delivery_log (requested_at_ms, phone_mask, purpose, status, reason)
		VALUES (CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3)) * 1000 AS SIGNED),?,?,?,?)`, phoneMask, purpose, smslog.Unconfirmed, "processing")
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (s *SMSDeliveryLog) Finish(ctx context.Context, id int64, outcome smslog.Outcome) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE sms_delivery_log SET status=?, reason=? WHERE id=? AND status=? AND reason='processing'`,
		outcome.Status, outcome.Reason, id, smslog.Unconfirmed)
	return err
}

func (s *SMSDeliveryLog) DiscardQueued(ctx context.Context, ids []int64) error {
	query, args, err := sqlx.In(`UPDATE sms_delivery_log SET status='not_sent', reason='queue_stopped'
		WHERE id IN (?) AND status='unconfirmed' AND reason='processing'`, ids)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, query, args...)
	return err
}

func (s *SMSDeliveryLog) Reconcile(ctx context.Context) (smslog.Backlog, error) {
	var sampledMS int64
	if err := s.db.GetContext(ctx, &sampledMS, `SELECT CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3)) * 1000 AS SIGNED)`); err != nil {
		return smslog.Backlog{}, err
	}
	// Live jobs have up to one minute including the SDK deadline, plus time
	// to publish the code, release the reservation and record the result.
	cutoff := sampledMS - (2 * time.Minute).Milliseconds()
	if _, err := s.db.ExecContext(ctx, `UPDATE sms_delivery_log SET reason='processing_expired'
		WHERE status='unconfirmed' AND reason='processing' AND requested_at_ms <= ?
		ORDER BY requested_at_ms, id LIMIT 256`, cutoff); err != nil {
		return smslog.Backlog{}, err
	}
	var remaining struct {
		Count  int64 `db:"count"`
		Oldest int64 `db:"oldest"`
	}
	if err := s.db.GetContext(ctx, &remaining, `SELECT COUNT(*) AS count, COALESCE(MIN(requested_at_ms), ?) AS oldest
		FROM sms_delivery_log WHERE status='unconfirmed' AND reason='processing' AND requested_at_ms <= ?`,
		sampledMS, cutoff); err != nil {
		return smslog.Backlog{}, err
	}
	return smslog.Backlog{Count: remaining.Count, Oldest: time.Duration(sampledMS-remaining.Oldest) * time.Millisecond, SampledUnix: sampledMS / 1000}, nil
}

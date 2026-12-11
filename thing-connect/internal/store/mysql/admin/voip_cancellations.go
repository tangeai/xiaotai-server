package adminmysql

import (
	"context"

	"github.com/jmoiron/sqlx"
	adminapp "thing-connect/internal/admin"
)

type voipCancellations struct{ db *sqlx.DB }

func NewVoipCancellationQueries(db *sqlx.DB) adminapp.VoipCancellationQueries {
	if db == nil {
		panic("VoIP cancellation queries require MySQL")
	}
	return &voipCancellations{db: db}
}

func (s *voipCancellations) ListVoipCancellations(ctx context.Context, cause string, page, size int) ([]adminapp.VoipCancellation, int64, error) {
	var total int64
	const filter = `cancel_cause=? AND cancel_pending_since IS NOT NULL`
	if err := s.db.GetContext(ctx, &total, `SELECT COUNT(*) FROM voip_shared_rooms
		FORCE INDEX (idx_voip_cancel_list) WHERE `+filter, cause); err != nil {
		return nil, 0, err
	}
	rows := make([]adminapp.VoipCancellation, 0)
	if page > 1 && int64(page-1) > (total-1)/int64(size) {
		return rows, total, nil
	}
	// Resolve device evidence only for the visible page. The composite index
	// includes the room primary key, keeping this order stable on equal times.
	err := s.db.SelectContext(ctx, &rows, `SELECT r.wx_app_id,r.room_id,r.device_id,r.cancel_cause,
		CASE WHEN r.ended_at IS NOT NULL THEN 'confirmed'
			WHEN r.tracking_closed_at IS NOT NULL THEN 'closed'
			WHEN r.cancel_state IN ('waiting_online','presence_unknown','guarded','publish_failed') THEN r.cancel_state
			WHEN r.unverified_at IS NOT NULL THEN 'unverified'
			ELSE 'dispatching' END AS state,
		r.dispatches,r.cancel_pending_since,c.last_online_at,r.device_rx_at,
		r.unverified_at,r.ended_at,r.tracking_closed_at,
		(r.unverified_at IS NOT NULL AND EXISTS(SELECT 1 FROM voip_shared_rooms past
			WHERE past.device_id=r.device_id AND past.ended_at>=TIMESTAMPADD(DAY,-30,CURRENT_TIMESTAMP(6)))) AS past_receipt
		FROM (SELECT wx_app_id,room_id,device_id,cancel_cause,cancel_pending_since,cancel_state,
			dispatches,device_rx_at,unverified_at,ended_at,tracking_closed_at
			FROM voip_shared_rooms FORCE INDEX (idx_voip_cancel_list) WHERE `+filter+`
			ORDER BY cancel_pending_since DESC,wx_app_id DESC,room_id DESC LIMIT ? OFFSET ?) r
		LEFT JOIN device_connection c ON c.device_id=r.device_id
		ORDER BY r.cancel_pending_since DESC,r.wx_app_id DESC,r.room_id DESC`, cause, size, (page-1)*size)
	return rows, total, err
}

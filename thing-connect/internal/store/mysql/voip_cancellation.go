package mysql

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/queuehealth"
	"thing-connect/internal/voip"
)

type voipCancelSchedule struct{ db *sqlx.DB }

func NewVoipCancelSchedule(db *sqlx.DB) voip.CancelSchedule {
	if db == nil {
		panic("VoIP cancellation requires MySQL")
	}
	return &voipCancelSchedule{db: db}
}

const cancellationOpen = `r.ended_at IS NULL AND r.tracking_closed_at IS NULL`
const cancellationNotExpired = `r.created_at > TIMESTAMPADD(HOUR,-24,CURRENT_TIMESTAMP(6))`
const cancellationDue = cancellationOpen + ` AND r.cancel_due_at<=CURRENT_TIMESTAMP(6) AND ` + cancellationNotExpired
const inactiveRoomAuthorization = `NOT EXISTS(SELECT /*+ QB_NAME(room_auth) */ 1 FROM voip_device_auth auth` + activeVoipBinding + `
	WHERE auth.wx_app_id=r.wx_app_id AND auth.wx_open_id=r.wx_open_id
	AND auth.device_id=r.device_id AND auth.share_id=r.share_id AND ` + activeVoipAuth + `)`
const cancellationCause = `CASE WHEN r.cancel_cause='revoked' OR i.share_id IS NOT NULL OR ` + inactiveRoomAuthorization +
	` THEN 'revoked' ELSE 'guest_hangup' END`

const claimCancellationQuery = `SELECT r.wx_app_id,r.room_id,r.device_id,r.wx_open_id,r.share_id,
	TIMESTAMPDIFF(MICROSECOND,CURRENT_TIMESTAMP(6),TIMESTAMPADD(HOUR,24,r.created_at)) AS tracking_left_micros,
	r.cancel_pending_since,r.cancel_due_at,r.dispatches,r.last_dispatch_conn_at,r.unverified_at
	FROM voip_shared_rooms r FORCE INDEX (idx_voip_cancel_due)
	WHERE ` + cancellationDue + ` ORDER BY r.cancel_due_at LIMIT 20 FOR UPDATE OF r SKIP LOCKED`

func (s *voipCancelSchedule) ClaimCancellation(ctx context.Context) ([]voip.CancelRoom, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var rooms []voip.CancelRoom
	if err := tx.SelectContext(ctx, &rooms, claimCancellationQuery); err != nil {
		return nil, err
	}
	if len(rooms) == 0 {
		return nil, nil
	}
	var lease time.Time
	if err := tx.GetContext(ctx, &lease, `SELECT TIMESTAMPADD(SECOND,30,CURRENT_TIMESTAMP(6))`); err != nil {
		return nil, err
	}
	keys := make([]voip.CancelRoomCursor, len(rooms))
	for i := range rooms {
		rooms[i].Lease = lease
		keys[i] = voip.CancelRoomCursor{AppID: rooms[i].AppID, RoomID: rooms[i].RoomID}
	}
	condition, args := roomCancellationKeys(keys)
	if _, err := tx.ExecContext(ctx, `UPDATE voip_shared_rooms r SET cancel_due_at=? WHERE `+condition,
		append([]any{lease}, args...)...); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return rooms, nil
}

func (s *voipCancelSchedule) CancellationTargets(ctx context.Context, devices []string) (map[string]voip.CancelTarget, error) {
	query, args, err := sqlx.In(`SELECT d.device_id,c.last_online_at,
		COALESCE(JSON_UNQUOTE(JSON_EXTRACT(p.profile,'$.hardware.board_model')),'') AS board_model,
		COALESCE(JSON_UNQUOTE(JSON_EXTRACT(p.profile,'$.firmware_version')),'') AS firmware_version
		FROM device_pool d LEFT JOIN device_connection c ON c.device_id=d.device_id
		LEFT JOIN device_profile p ON p.device_id=d.device_id WHERE d.device_id IN (?)`, devices)
	if err != nil {
		return nil, err
	}
	var targets []voip.CancelTarget
	if err := s.db.SelectContext(ctx, &targets, query, args...); err != nil {
		return nil, err
	}
	result := make(map[string]voip.CancelTarget, len(targets))
	for _, target := range targets {
		result[target.DeviceID] = target
	}
	return result, nil
}

func (s *voipCancelSchedule) FinishCancellation(ctx context.Context, room voip.CancelRoom, progress voip.CancelProgress) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE voip_shared_rooms r SET
		r.cancel_due_at=LEAST(TIMESTAMPADD(MICROSECOND,?,CURRENT_TIMESTAMP(6)),TIMESTAMPADD(HOUR,24,r.created_at)),
		r.cancel_state=?,r.dispatches=r.dispatches+IF(? AND r.dispatches<3,1,0),
		r.last_dispatch_conn_at=COALESCE(GREATEST(r.last_dispatch_conn_at,?),r.last_dispatch_conn_at,?),
		r.device_rx_at=IF(?,CURRENT_TIMESTAMP(6),r.device_rx_at),
		r.unverified_at=IF(?,COALESCE(r.unverified_at,CURRENT_TIMESTAMP(6)),r.unverified_at)
		WHERE r.wx_app_id=? AND r.room_id=? AND r.cancel_due_at=? AND `+cancellationOpen,
		progress.Delay.Microseconds(), progress.State, progress.BrokerOK, progress.Connection, progress.Connection,
		progress.UnlinkedACK, progress.Unverified, room.AppID, room.RoomID, room.Lease)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// MaterializeCancellation inherits the event timestamp before deleting any
// event. Legacy workers still have cancel_pending_since and next_cancel_at.
func (s *voipCancelSchedule) MaterializeCancellation(ctx context.Context) error {
	const unmarked = `(r.cancel_pending_since IS NULL OR r.cancel_cause IS NULL OR r.cancel_cause='guest_hangup')`
	var rows []voip.CancelRoomCursor
	if err := s.db.SelectContext(ctx, &rows, `SELECT r.wx_app_id,r.room_id
		FROM device_share_invalidations i STRAIGHT_JOIN voip_shared_rooms r FORCE INDEX (idx_voip_shared_room_share)
		  ON i.share_id=r.share_id
		WHERE `+cancellationOpen+` AND `+unmarked+` ORDER BY i.share_id LIMIT 200`); err != nil {
		return err
	}
	if len(rows) > 0 {
		condition, args := roomCancellationKeys(rows)
		_, err := s.db.ExecContext(ctx, `UPDATE voip_shared_rooms r JOIN device_share_invalidations i ON i.share_id=r.share_id
			SET r.next_cancel_at=IF(r.cancel_pending_since IS NULL,CURRENT_TIMESTAMP(6),r.next_cancel_at),
				r.cancel_pending_since=`+roomPendingSince+`,
				r.cancel_cause='revoked',
				r.cancel_due_at=COALESCE(r.cancel_due_at,TIMESTAMPADD(MICROSECOND,FLOOR(RAND()*5000000),CURRENT_TIMESTAMP(6)))
			WHERE `+cancellationOpen+` AND `+unmarked+` AND `+condition, args...)
		if err != nil {
			return err
		}
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM device_share_invalidations
		WHERE NOT EXISTS (SELECT 1 FROM voip_shared_rooms r WHERE r.share_id=device_share_invalidations.share_id
		AND `+cancellationOpen+` AND `+unmarked+`) LIMIT 100`); err != nil {
		return err
	}

	// Rows written by the legacy worker have a pending timestamp but no V2
	// due time. Never interpret the historical attempts counter as delivery.
	rows = nil
	err := s.db.SelectContext(ctx, &rows, `SELECT r.wx_app_id,r.room_id
		FROM voip_shared_rooms r FORCE INDEX (idx_voip_cancel_due) WHERE `+cancellationOpen+`
		AND r.cancel_due_at IS NULL AND r.cancel_pending_since IS NOT NULL LIMIT 500`)
	if err != nil || len(rows) == 0 {
		return err
	}
	condition, args := roomCancellationKeys(rows)
	_, err = s.db.ExecContext(ctx, `UPDATE voip_shared_rooms r`+roomInvalidation+`
		SET r.cancel_cause=`+cancellationCause+`,r.cancel_due_at=CURRENT_TIMESTAMP(6)
		WHERE `+cancellationOpen+` AND r.cancel_due_at IS NULL AND r.cancel_pending_since IS NOT NULL AND `+condition, args...)
	return err
}

func roomCancellationKeys(rooms []voip.CancelRoomCursor) (string, []any) {
	args := make([]any, 0, 2*len(rooms))
	var query strings.Builder
	query.WriteString("(r.wx_app_id,r.room_id) IN (")
	for i, room := range rooms {
		if i != 0 {
			query.WriteByte(',')
		}
		query.WriteString("(?,?)")
		args = append(args, room.AppID, room.RoomID)
	}
	query.WriteByte(')')
	return query.String(), args
}

func (s *voipCancelSchedule) SweepCancellation(ctx context.Context, cursor voip.CancelRoomCursor) (voip.CancelRoomCursor, error) {
	type candidate struct {
		voip.CancelRoomCursor
		Revoked bool `db:"revoked"`
	}
	var page []candidate
	// The derived page is materialized before the correlated access check.
	err := s.db.SelectContext(ctx, &page, `SELECT /*+ NO_SEMIJOIN(@room_auth) */ r.wx_app_id,r.room_id,
			`+inactiveRoomAuthorization+` AS revoked
		FROM (SELECT wx_app_id,room_id,device_id,wx_open_id,share_id FROM voip_shared_rooms
			FORCE INDEX (idx_voip_cancel_open)
			WHERE ended_at IS NULL AND tracking_closed_at IS NULL AND cancel_pending_since IS NULL
			AND (wx_app_id>? OR (wx_app_id=? AND room_id>?))
			ORDER BY wx_app_id,room_id LIMIT 500) r`, cursor.AppID, cursor.AppID, cursor.RoomID)
	if err != nil {
		return cursor, err
	}
	revoked := make([]voip.CancelRoomCursor, 0, len(page))
	for _, row := range page {
		if row.Revoked {
			revoked = append(revoked, row.CancelRoomCursor)
		}
	}
	if len(revoked) > 0 {
		condition, args := roomCancellationKeys(revoked)
		_, err := s.db.ExecContext(ctx, `UPDATE /*+ NO_SEMIJOIN(@room_auth) */ voip_shared_rooms r
			SET r.cancel_pending_since=CURRENT_TIMESTAMP(6),r.cancel_cause='revoked',
				r.cancel_due_at=CURRENT_TIMESTAMP(6),r.next_cancel_at=CURRENT_TIMESTAMP(6)
			WHERE `+cancellationOpen+` AND r.cancel_pending_since IS NULL AND `+condition+` AND `+inactiveRoomAuthorization, args...)
		if err != nil {
			return cursor, err
		}
	}
	if len(page) < 500 {
		return voip.CancelRoomCursor{}, nil
	}
	return page[len(page)-1].CancelRoomCursor, nil
}

func (s *voipCancelSchedule) ExpireCancellation(ctx context.Context) (int64, error) {
	var rooms []voip.CancelRoomCursor
	err := s.db.SelectContext(ctx, &rooms, `SELECT r.wx_app_id,r.room_id
		FROM voip_shared_rooms r FORCE INDEX (idx_voip_cancel_expiry)
		WHERE `+cancellationOpen+` AND r.created_at<=TIMESTAMPADD(HOUR,-24,CURRENT_TIMESTAMP(6))
		ORDER BY r.created_at LIMIT 500`)
	if err != nil || len(rooms) == 0 {
		return 0, err
	}
	keys, args := roomCancellationKeys(rooms)
	result, err := s.db.ExecContext(ctx, `UPDATE /*+ NO_SEMIJOIN(@room_auth) */ voip_shared_rooms r`+roomInvalidation+`
		SET r.cancel_cause=IF(`+roomRevoked+`,`+cancellationCause+`,NULL),
			r.close_reason=IF(`+roomRevoked+`,'expired','aged_out'),
			r.cancel_pending_since=COALESCE(`+roomPendingSince+`,IF(r.cancel_cause='revoked',CURRENT_TIMESTAMP(6),NULL)),
			r.tracking_closed_at=CURRENT_TIMESTAMP(6),r.cancel_due_at=NULL,r.next_cancel_at='9999-01-01'
		WHERE `+cancellationOpen+` AND `+keys, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *voipCancelSchedule) PruneCancellation(ctx context.Context) (int64, error) {
	// Late receipts extend retention from the device confirmation time.
	ack, err := s.db.ExecContext(ctx, `DELETE FROM voip_shared_rooms
		WHERE ended_at<TIMESTAMPADD(DAY,-30,CURRENT_TIMESTAMP(6)) LIMIT 1000`)
	if err != nil {
		return 0, err
	}
	closed, err := s.db.ExecContext(ctx, `DELETE FROM voip_shared_rooms
		WHERE ended_at IS NULL AND tracking_closed_at<TIMESTAMPADD(DAY,-30,CURRENT_TIMESTAMP(6)) LIMIT 1000`)
	if err != nil {
		return 0, err
	}
	a, err := ack.RowsAffected()
	if err != nil {
		return 0, err
	}
	b, err := closed.RowsAffected()
	return a + b, err
}

func (s *voipCancelSchedule) Backlog(ctx context.Context) (queuehealth.Backlog, error) {
	var b queuehealth.Backlog
	var age int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*),
		COALESCE(TIMESTAMPDIFF(MICROSECOND,MIN(r.cancel_due_at),CURRENT_TIMESTAMP(6)),0)
		FROM voip_shared_rooms r FORCE INDEX (idx_voip_cancel_due) WHERE `+cancellationDue).Scan(&b.Pending, &age)
	b.OldestAge = time.Duration(age) * time.Microsecond
	return b, err
}

func (s *voipCancelSchedule) CancellationRisk(ctx context.Context) (map[string]int64, error) {
	type risk struct {
		Cause      string `db:"cause"`
		State      string `db:"state"`
		Count      int64  `db:"count"`
		Unverified int64  `db:"unverified"`
		Age        int64  `db:"oldest_seconds"`
		Known      int64  `db:"previously_confirmed"`
	}
	var rows []risk
	err := s.db.SelectContext(ctx, &rows, `SELECT r.cancel_cause AS cause,
		CASE WHEN r.cancel_state IN ('waiting_online','presence_unknown') THEN r.cancel_state
			WHEN r.unverified_at IS NOT NULL THEN 'unverified' ELSE 'dispatching' END AS state,
		COUNT(*) AS count,SUM(r.unverified_at IS NOT NULL) AS unverified,
		COALESCE(TIMESTAMPDIFF(SECOND,MIN(r.unverified_at),CURRENT_TIMESTAMP(6)),0) AS oldest_seconds,
		SUM(r.cancel_cause='revoked' AND r.unverified_at IS NOT NULL AND EXISTS(
			SELECT 1 FROM voip_shared_rooms past FORCE INDEX (idx_voip_cancel_device_receipt)
			WHERE past.device_id=r.device_id AND past.ended_at>=TIMESTAMPADD(DAY,-30,CURRENT_TIMESTAMP(6))
		)) AS previously_confirmed
		FROM voip_shared_rooms r FORCE INDEX (idx_voip_cancel_open)
		WHERE `+cancellationOpen+` AND r.cancel_pending_since IS NOT NULL AND r.cancel_cause IS NOT NULL
		GROUP BY cause,state`)
	if err != nil {
		return nil, err
	}
	const prefix = voip.CancelMetricsPrefix + "_"
	values := map[string]int64{
		prefix + "unverified_from_acking_device":              0,
		prefix + "unverified_revoked":                         0,
		prefix + "oldest_unverified_age_seconds_revoked":      0,
		prefix + "oldest_unverified_age_seconds_guest_hangup": 0,
	}
	for _, cause := range []string{"revoked", "guest_hangup"} {
		for _, state := range []string{"waiting_online", "presence_unknown", "dispatching", "unverified"} {
			values[prefix+"open_"+state+"_"+cause] = 0
		}
	}
	for _, row := range rows {
		values[prefix+"open_"+row.State+"_"+row.Cause] = row.Count
		age := prefix + "oldest_unverified_age_seconds_" + row.Cause
		values[age] = max(values[age], row.Age)
		values[prefix+"unverified_from_acking_device"] += row.Known
		if row.Cause == "revoked" {
			values[prefix+"unverified_revoked"] += row.Unverified
		}
	}
	var receipts struct {
		Confirmed int64 `db:"confirmed"`
		Late      int64 `db:"late"`
	}
	err = s.db.GetContext(ctx, &receipts, `SELECT COUNT(*) AS confirmed,
		COALESCE(SUM(unverified_at IS NOT NULL OR tracking_closed_at IS NOT NULL),0) AS late
		FROM voip_shared_rooms WHERE ended_at>=TIMESTAMPADD(DAY,-30,CURRENT_TIMESTAMP(6)) AND cancel_cause IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	values[prefix+"ack_retained"] = receipts.Confirmed
	values[prefix+"late_ack_retained"] = receipts.Late
	return values, nil
}

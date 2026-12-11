package mysql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/queuehealth"
	"thing-connect/internal/voip"
)

type voipSharedRooms struct{ db *sqlx.DB }

func NewVoipSharedRooms(db *sqlx.DB) voip.SharedRoomStore { return &voipSharedRooms{db: db} }

func (s *voipSharedRooms) TrackSharedRoom(ctx context.Context, r voip.SharedRoom, authorizationID int64) error {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := readShareBinding(ctx, tx, r.DeviceID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return voip.ErrSharedCallUnavailable
		}
		return err
	}
	var recipient int64
	err = tx.GetContext(ctx, &recipient, `SELECT auth.share_recipient FROM voip_device_auth auth`+activeVoipBinding+
		` WHERE auth.device_id=? AND auth.wx_app_id=? AND auth.wx_open_id=? AND auth.share_id=? AND auth.id=? AND `+activeVoipAuth+` FOR SHARE OF auth`,
		r.DeviceID, r.AppID, r.OpenID, r.ShareID, authorizationID)
	if errors.Is(err, sql.ErrNoRows) {
		return voip.ErrSharedCallUnavailable
	}
	if err != nil {
		return err
	}
	shareID, err := lockingDeviceShareID(ctx, tx, r.DeviceID, recipient)
	if err != nil {
		return err
	}
	if shareID != r.ShareID {
		return voip.ErrSharedCallUnavailable
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO voip_shared_rooms(wx_app_id,room_id,device_id,wx_open_id,share_id,next_cancel_at)
		VALUES(?,?,?,?,?,CURRENT_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE room_id=room_id`, r.AppID, r.RoomID, r.DeviceID, r.OpenID, r.ShareID)
	if err != nil {
		return err
	}
	var actual voip.SharedRoom
	err = tx.GetContext(ctx, &actual, `SELECT wx_app_id,room_id,device_id,wx_open_id,share_id FROM voip_shared_rooms
		WHERE wx_app_id=? AND room_id=? AND ended_at IS NULL AND tracking_closed_at IS NULL AND cancel_pending_since IS NULL`, r.AppID, r.RoomID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && actual != r {
		return voip.ErrSharedCallUnavailable
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

const roomInvalidation = ` LEFT JOIN device_share_invalidations i ON i.share_id=r.share_id`
const roomPendingSince = `CASE WHEN r.cancel_pending_since IS NULL THEN i.invalidated_at
	WHEN i.invalidated_at IS NULL THEN r.cancel_pending_since
	ELSE LEAST(r.cancel_pending_since,i.invalidated_at) END`

const roomRevoked = `(r.cancel_pending_since IS NOT NULL OR i.share_id IS NOT NULL OR NOT EXISTS(SELECT 1 FROM voip_device_auth auth` + activeVoipBinding + `
	WHERE auth.wx_app_id=r.wx_app_id AND auth.wx_open_id=r.wx_open_id
	AND auth.device_id=r.device_id AND auth.share_id=r.share_id AND ` + activeVoipAuth + `))`

func (s *voipSharedRooms) RequestCancel(ctx context.Context, room voip.SharedRoom) error {
	result, err := s.db.ExecContext(ctx, `UPDATE voip_shared_rooms
		SET next_cancel_at=CURRENT_TIMESTAMP(6),cancel_due_at=CURRENT_TIMESTAMP(6),
			cancel_cause='guest_hangup', cancel_pending_since=COALESCE(cancel_pending_since,CURRENT_TIMESTAMP(6))
		WHERE wx_app_id=? AND room_id=? AND device_id=? AND wx_open_id=? AND share_id=?
			AND ended_at IS NULL AND tracking_closed_at IS NULL AND cancel_pending_since IS NULL`,
		room.AppID, room.RoomID, room.DeviceID, room.OpenID, room.ShareID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected > 0 {
		return err
	}
	var found bool
	err = s.db.GetContext(ctx, &found, `SELECT EXISTS(SELECT 1 FROM voip_shared_rooms
		WHERE wx_app_id=? AND room_id=? AND device_id=? AND wx_open_id=? AND share_id=?)`,
		room.AppID, room.RoomID, room.DeviceID, room.OpenID, room.ShareID)
	if err == nil && !found {
		return voip.ErrSharedCallUnavailable
	}
	return err
}

func (s *voipSharedRooms) ClaimRevokedRooms(ctx context.Context) ([]voip.SharedRoom, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var rows []voip.SharedRoom
	err = tx.SelectContext(ctx, &rows, `SELECT r.wx_app_id,r.room_id,r.device_id,r.wx_open_id,r.share_id FROM voip_shared_rooms r`+roomInvalidation+`
		WHERE r.ended_at IS NULL AND r.next_cancel_at<=CURRENT_TIMESTAMP(6) AND `+roomRevoked+`
		ORDER BY r.next_cancel_at LIMIT 20 FOR UPDATE OF r SKIP LOCKED`)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		_, err = tx.ExecContext(ctx, `UPDATE voip_shared_rooms r`+roomInvalidation+` SET
			r.cancel_pending_since=COALESCE(`+roomPendingSince+`,CURRENT_TIMESTAMP(6)),
			r.next_cancel_at=TIMESTAMPADD(SECOND,POW(2,LEAST(r.attempts+1,5)),CURRENT_TIMESTAMP(6)),
			r.attempts=r.attempts+1 WHERE r.wx_app_id=? AND r.room_id=?`, row.AppID, row.RoomID)
		if err != nil {
			return nil, err
		}
	}
	// A deleted grant cannot open any more rooms. Keep its event until no
	// outstanding room needs it, including rooms leased by other workers.
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_share_invalidations
		WHERE NOT EXISTS (SELECT 1 FROM voip_shared_rooms r
			WHERE r.share_id=device_share_invalidations.share_id AND r.ended_at IS NULL)
		LIMIT 100`); err != nil {
		return nil, err
	}
	return rows, tx.Commit()
}

func (s *voipSharedRooms) ConfirmEnded(ctx context.Context, device, app, room string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE voip_shared_rooms SET ended_at=COALESCE(ended_at,CURRENT_TIMESTAMP(6))
		WHERE wx_app_id=? AND room_id=? AND device_id=?`, app, room, device)
	return err
}

func (s *voipSharedRooms) Backlog(ctx context.Context) (queuehealth.Backlog, error) {
	var b queuehealth.Backlog
	var age int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(MAX(TIMESTAMPDIFF(MICROSECOND,`+roomPendingSince+`,CURRENT_TIMESTAMP(6))),0)
		FROM voip_shared_rooms r`+roomInvalidation+` WHERE r.ended_at IS NULL AND r.tracking_closed_at IS NULL AND `+roomRevoked).Scan(&b.Pending, &age)
	b.OldestAge = time.Duration(age) * time.Microsecond
	return b, err
}

func (s *voipSharedRooms) RevokedContacts(ctx context.Context) ([]voip.ActiveContactUpdate, error) {
	var items []voip.ActiveContactUpdate
	err := s.db.SelectContext(ctx, &items, `SELECT auth.id,auth.share_id,auth.device_id FROM voip_device_auth auth
		WHERE auth.share_id>0 AND auth.auth_status='active' AND NOT EXISTS (
			SELECT 1 FROM device_bind d JOIN device_shares s ON `+currentShareBinding+`
			JOIN users owner ON owner.id=s.owner_id AND owner.status=1
			JOIN users viewer ON viewer.id=s.claimed_by AND viewer.status=1
			WHERE s.id=auth.share_id AND s.device_id=auth.device_id AND s.claimed_by=auth.share_recipient) ORDER BY auth.id LIMIT 20`)
	return items, err
}

func (s *voipSharedRooms) CompleteRevokedContact(ctx context.Context, v voip.ActiveContactUpdate) error {
	_, err := s.db.ExecContext(ctx, `UPDATE voip_device_auth SET auth_status='invalid',invalid_reason='share_revoked',invalid_at=CURRENT_TIMESTAMP
		WHERE id=? AND share_id=? AND auth_status='active'`, v.ID, v.ShareID)
	return err
}

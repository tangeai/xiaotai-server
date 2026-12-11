package mysql

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/voip"
)

type voipAuthorizations struct{ db *sqlx.DB }

func NewVoipAuthorizations(db *sqlx.DB) voip.AuthorizationStore { return &voipAuthorizations{db: db} }

const activeVoipBinding = `
	JOIN device_bind d ON d.device_id=auth.device_id AND d.user_id>0
	LEFT JOIN device_shares s ON s.id=auth.share_id AND ` + currentShareBinding + `
		AND s.claimed_by=auth.share_recipient
	LEFT JOIN users share_owner ON share_owner.id=s.owner_id AND share_owner.status=1
	LEFT JOIN users share_recipient ON share_recipient.id=s.claimed_by AND share_recipient.status=1
`

const activeVoipAuth = `auth.auth_status='active' AND
	(auth.share_id=0 OR (s.id IS NOT NULL AND share_owner.id IS NOT NULL AND share_recipient.id IS NOT NULL))`

func (s *voipAuthorizations) GrantForUser(ctx context.Context, device string, user int64) (voip.DeviceGrant, error) {
	var g voip.DeviceGrant
	err := s.db.GetContext(ctx, &g, `SELECT d.device_name,IF(d.user_id=?,0,COALESCE(s.id,0)) AS share_id
		FROM device_bind d
		LEFT JOIN device_shares s ON `+currentShareBinding+` AND s.claimed_by=?
		LEFT JOIN users share_owner ON share_owner.id=s.owner_id AND share_owner.status=1
		LEFT JOIN users share_recipient ON share_recipient.id=s.claimed_by AND share_recipient.status=1
		WHERE d.device_id=? AND d.user_id>0 AND (d.user_id=? OR
			(s.id IS NOT NULL AND share_owner.id IS NOT NULL AND share_recipient.id IS NOT NULL))`, user, user, device, user)
	if errors.Is(err, sql.ErrNoRows) {
		err = voip.ErrAuthorizationForbidden
	}
	return g, err
}

func lockVoipGrant(ctx context.Context, tx *sqlx.Tx, device string, user int64) (voip.DeviceGrant, error) {
	var owner int64
	var grant voip.DeviceGrant
	err := tx.QueryRowContext(ctx, `SELECT user_id,device_name FROM device_bind WHERE device_id=? AND user_id>0 FOR UPDATE`, device).Scan(&owner, &grant.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return grant, voip.ErrAuthorizationForbidden
	}
	if err != nil || user == owner {
		return grant, err
	}
	grant.ShareID, err = lockingDeviceShareID(ctx, tx, device, user)
	if err == nil && grant.ShareID == 0 {
		err = voip.ErrAuthorizationForbidden
	}
	return grant, err
}

func (s *voipAuthorizations) SaveAuthorization(ctx context.Context, in voip.AuthorizationInput) (bool, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	grant, err := lockVoipGrant(ctx, tx, in.DeviceID, in.UserID)
	if err != nil {
		return false, err
	}
	currentName := strings.TrimSpace(grant.Name)
	if in.Created && (currentName == "" || currentName != in.DeviceName) {
		return false, voip.ErrAuthorizationDeviceName
	}

	var previous struct {
		ModelID   string `db:"wx_model_id"`
		Name      string `db:"authorized_device_name"`
		Status    string `db:"auth_status"`
		ShareID   int64  `db:"share_id"`
		Recipient int64  `db:"share_recipient"`
	}
	err = tx.GetContext(ctx, &previous, `SELECT wx_model_id,authorized_device_name,auth_status,share_id,share_recipient
		FROM voip_device_auth WHERE device_id=? AND wx_open_id=? AND wx_app_id=? FOR UPDATE`,
		in.DeviceID, in.OpenID, in.AppID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil {
		// A single OpenID cannot take over another account's existing device
		// authorization. The same guest may explicitly authorize a new share.
		if (previous.ShareID == 0) != (grant.ShareID == 0) || grant.ShareID != 0 && previous.Recipient != in.UserID {
			return false, voip.ErrAuthorizationIdentity
		}
	}
	name := previous.Name
	if name == "" || in.Created {
		name = in.DeviceName
	}
	recipient := int64(0)
	if grant.ShareID != 0 {
		recipient = in.UserID
	}
	changed := err != nil || previous.Status != "active" || previous.Name != name || previous.ModelID != in.ModelID || previous.ShareID != grant.ShareID
	_, err = tx.ExecContext(ctx, `INSERT INTO voip_device_auth
		(device_id,wx_open_id,wx_app_id,wx_model_id,authorized_device_name,auth_status,last_verified_at,share_id,share_recipient)
		VALUES(?,?,?,?,?,'active',CURRENT_TIMESTAMP,?,?)
		ON DUPLICATE KEY UPDATE wx_model_id=VALUES(wx_model_id),authorized_device_name=VALUES(authorized_device_name),
			auth_status='active',invalid_reason='',invalid_at=NULL,last_verified_at=VALUES(last_verified_at),share_id=VALUES(share_id)`,
		in.DeviceID, in.OpenID, in.AppID, in.ModelID, name, grant.ShareID, recipient)
	if err != nil {
		return false, err
	}
	return changed, tx.Commit()
}

func (s *voipAuthorizations) DeleteAuthorization(ctx context.Context, device, openid, appid string, user int64) (bool, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	grant, err := lockVoipGrant(ctx, tx, device, user)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM voip_device_auth WHERE device_id=? AND wx_open_id=? AND wx_app_id=? AND share_id=?
		AND (share_id=0 OR share_recipient=?)`, device, openid, appid, grant.ShareID, user)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if n > 0 {
		if err := markAuthorizationRoomsPending(ctx, tx, device, appid, openid, grant.ShareID); err != nil {
			return false, err
		}
	}
	return n > 0, tx.Commit()
}

func (s *voipAuthorizations) InvalidateAuthorization(ctx context.Context, device string, contact voip.ActiveContact, reason string) error {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE voip_device_auth
		SET auth_status='invalid',invalid_reason=?,invalid_at=CURRENT_TIMESTAMP
		WHERE id=? AND share_id=? AND device_id=? AND auth_status='active'`, reason, contact.ID, contact.ShareID, device)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		if err := markAuthorizationRoomsPending(ctx, tx, device, contact.AppID, contact.OpenID, contact.ShareID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func markAuthorizationRoomsPending(ctx context.Context, tx *sqlx.Tx, device, app, openID string, shareID int64) error {
	if shareID == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE voip_shared_rooms SET
		next_cancel_at=IF(cancel_pending_since IS NULL,CURRENT_TIMESTAMP(6),next_cancel_at),
		cancel_due_at=COALESCE(cancel_due_at,CURRENT_TIMESTAMP(6)),cancel_cause='revoked',
		cancel_pending_since=COALESCE(cancel_pending_since,CURRENT_TIMESTAMP(6)) WHERE device_id=? AND wx_app_id=? AND wx_open_id=? AND share_id=?
		AND ended_at IS NULL AND tracking_closed_at IS NULL AND (cancel_cause IS NULL OR cancel_cause<>'revoked')`, device, app, openID, shareID)
	return err
}

func (s *voipAuthorizations) ListUserAuthorizations(ctx context.Context, app, openid string, user int64) ([]voip.UserAuthorization, error) {
	rows := make([]voip.UserAuthorization, 0)
	err := s.db.SelectContext(ctx, &rows, `SELECT auth.device_id,auth.device_remark AS remark,auth.authorized_device_name,auth.auth_status
		FROM voip_device_auth auth`+activeVoipBinding+` WHERE auth.wx_app_id=? AND auth.wx_open_id=? AND `+activeVoipAuth+`
		AND ((auth.share_id=0 AND d.user_id=?) OR (auth.share_id>0 AND auth.share_recipient=?)) ORDER BY auth.created_at DESC`, app, openid, user, user)
	return rows, err
}

const selectVoipContacts = `SELECT auth.id,auth.wx_open_id,auth.wx_app_id,auth.wx_model_id,auth.device_remark AS remark,auth.created_at,auth.share_id
	FROM voip_device_auth auth` + activeVoipBinding + ` WHERE auth.device_id=? AND ` + activeVoipAuth

func (s *voipAuthorizations) ActiveContacts(ctx context.Context, device string) ([]voip.ActiveContact, error) {
	rows := make([]voip.ActiveContact, 0)
	err := s.db.SelectContext(ctx, &rows, selectVoipContacts+` ORDER BY (auth.share_id<>0),auth.created_at DESC`, device)
	return rows, err
}

func (s *voipAuthorizations) FindActiveContact(ctx context.Context, device, openid, app string) (voip.ActiveContact, error) {
	var contact voip.ActiveContact
	err := s.db.GetContext(ctx, &contact, selectVoipContacts+` AND auth.wx_open_id=? AND auth.wx_app_id=? LIMIT 1`, device, openid, app)
	return contact, err
}

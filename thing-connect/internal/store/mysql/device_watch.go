package mysql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/devicewatch"
)

type deviceWatch struct{ db *sqlx.DB }

func NewDeviceWatch(db *sqlx.DB) devicewatch.Store { return &deviceWatch{db: db} }

func watchGate(ctx context.Context, tx *sqlx.Tx, device string) (bool, error) {
	var raw []byte
	err := tx.GetContext(ctx, &raw, `SELECT profile FROM device_profile WHERE device_id=? FOR SHARE`, device)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return deviceprofile.HasWatchLease(raw), err
}

func watchRole(ctx context.Context, tx *sqlx.Tx, binding shareBinding, device string, viewer int64) (int64, error) {
	if viewer == binding.Owner {
		err := activeShareAccounts(ctx, tx, viewer)
		if errors.Is(err, deviceshare.ErrUnavailable) {
			return 0, devicewatch.ErrDenied
		}
		return 0, err
	}
	share, err := lockingDeviceShareID(ctx, tx, device, viewer)
	if err == nil && share == 0 {
		return 0, devicewatch.ErrDenied
	}
	return share, err
}

func (s *deviceWatch) Open(ctx context.Context, device string, viewer int64, session string, digest devicewatch.Digest, ttl time.Duration) (devicewatch.Credential, error) {
	var result devicewatch.Credential
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	binding, err := readShareBinding(ctx, tx, device)
	if errors.Is(err, sql.ErrNoRows) {
		return result, devicewatch.ErrDenied
	}
	if err != nil {
		return result, err
	}
	share, err := watchRole(ctx, tx, binding, device, viewer)
	if err != nil {
		return result, err
	}
	result.IsOwner, result.BindingRevision = share == 0, binding.Revision
	result.Gated, err = watchGate(ctx, tx, device)
	if err != nil {
		return result, err
	}
	if share > 0 && !result.Gated {
		return result, devicewatch.ErrDenied
	}
	err = tx.QueryRowContext(ctx, `SELECT d.device_name,p.device_key FROM device_bind d
		JOIN device_pool p ON p.device_id=d.device_id WHERE d.id=?`, binding.ID).Scan(&result.DeviceName, &result.DeviceKey)
	if errors.Is(err, sql.ErrNoRows) {
		return result, devicewatch.ErrDenied
	}
	if err != nil {
		return result, err
	}
	if result.Gated {
		_, err = tx.ExecContext(ctx, `INSERT INTO device_watch_sessions
			(session_id,grant_digest,device_id,binding_id,binding_revision,viewer_id,share_id,open_until)
			VALUES(?,?,?,?,?,?,?,TIMESTAMPADD(MICROSECOND,?,CURRENT_TIMESTAMP(6)))`,
			session, digest[:], device, binding.ID, binding.Revision, viewer, share, ttl.Microseconds())
		if err != nil {
			return result, err
		}
	}
	return result, tx.Commit()
}

func (s *deviceWatch) Lease(ctx context.Context, device, connection, session string, digest *devicewatch.Digest, ttl time.Duration) (devicewatch.Lease, error) {
	var lease devicewatch.Lease
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return lease, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO device_watch_connections (device_id,connection_id)
        VALUES (?,?) ON DUPLICATE KEY UPDATE last_seen_at=CURRENT_TIMESTAMP(6)`, device, connection)
	if err != nil {
		return lease, err
	}
	var ended bool
	err = tx.GetContext(ctx, &ended, `SELECT ended_at IS NOT NULL FROM device_watch_connections
        WHERE device_id=? AND connection_id=?`, device, connection)
	if err != nil {
		return lease, err
	}
	if ended {
		return lease, devicewatch.ErrDenied
	}
	binding, err := readShareBinding(ctx, tx, device)
	if errors.Is(err, sql.ErrNoRows) {
		return lease, devicewatch.ErrDenied
	}
	if err != nil {
		return lease, err
	}
	gated, err := watchGate(ctx, tx, device)
	if err != nil {
		return lease, err
	}
	if !gated {
		return lease, devicewatch.ErrDenied
	}
	query := `SELECT session_id, viewer_id,share_id,COALESCE(connection_id,'') AS connection_id,
		open_until>CURRENT_TIMESTAMP(6) AS grant_open,
		COALESCE(lease_until>CURRENT_TIMESTAMP(6),FALSE) AS lease_open
		FROM device_watch_sessions
		WHERE device_id=? AND binding_id=? AND binding_revision=? AND ended_at IS NULL AND `
	args := []any{device, binding.ID, binding.Revision}
	if digest != nil {
		query += `grant_digest=? FOR UPDATE`
		args = append(args, digest[:])
	} else {
		query += `session_id=? FOR UPDATE`
		args = append(args, session)
	}
	var row struct {
		Session    string `db:"session_id"`
		Viewer     int64  `db:"viewer_id"`
		Share      int64  `db:"share_id"`
		Connection string `db:"connection_id"`
		GrantOpen  bool   `db:"grant_open"`
		LeaseOpen  bool   `db:"lease_open"`
	}
	err = tx.GetContext(ctx, &row, query, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return lease, devicewatch.ErrDenied
	}
	if err != nil {
		return lease, err
	}
	if row.Connection == "" {
		if digest == nil || !row.GrantOpen {
			return lease, devicewatch.ErrDenied
		}
		var used bool
		if err := tx.GetContext(ctx, &used, `SELECT EXISTS(SELECT 1 FROM device_watch_sessions
            WHERE device_id=? AND connection_id=?)`, device, connection); err != nil {
			return lease, err
		}
		if used {
			return lease, devicewatch.ErrDenied
		}
	} else if row.Connection != connection || !row.LeaseOpen || digest != nil && !row.GrantOpen {
		return lease, devicewatch.ErrDenied
	}
	share, err := watchRole(ctx, tx, binding, device, row.Viewer)
	if err != nil {
		return lease, err
	}
	if share != row.Share {
		return lease, devicewatch.ErrDenied
	}
	_, err = tx.ExecContext(ctx, `UPDATE device_watch_sessions SET connection_id=?,lease_until=TIMESTAMPADD(MICROSECOND,?,CURRENT_TIMESTAMP(6))
		WHERE session_id=?`, connection, ttl.Microseconds(), row.Session)
	if err != nil {
		return lease, err
	}
	role := "owner"
	if share > 0 {
		role = "guest"
	}
	return devicewatch.Lease{SessionID: row.Session, LeaseMs: ttl.Milliseconds(), Role: role, Talkback: true}, tx.Commit()
}

func (s *deviceWatch) Finish(ctx context.Context, device, connection, session string) error {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Persist the terminal connection first, sharing the same lock order as
	// Lease. A delayed initial request can never reopen it after this commit.
	_, err = tx.ExecContext(ctx, `INSERT INTO device_watch_connections(device_id,connection_id,ended_at)
        VALUES(?,?,CURRENT_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE
        ended_at=COALESCE(ended_at,CURRENT_TIMESTAMP(6)),last_seen_at=CURRENT_TIMESTAMP(6)`, device, connection)
	if err != nil {
		return err
	}
	query := `UPDATE device_watch_sessions SET ended_at=COALESCE(ended_at,CURRENT_TIMESTAMP(6))
        WHERE device_id=? AND connection_id=?`
	args := []any{device, connection}
	if session != "" {
		query += ` AND session_id=?`
		args = append(args, session)
	}
	if _, err = tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *deviceWatch) Prune(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM device_watch_sessions WHERE open_until<CURRENT_TIMESTAMP(6) - INTERVAL 1 DAY
		AND (lease_until IS NULL OR lease_until<CURRENT_TIMESTAMP(6) - INTERVAL 1 DAY) LIMIT 1000`)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM device_watch_connections
        WHERE last_seen_at<CURRENT_TIMESTAMP(6) - INTERVAL 1 DAY LIMIT 1000`)
	return err
}

package mysql

import (
	"context"
	"database/sql"
	"errors"

	driver "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"thing-connect/internal/deviceshare"
)

type deviceShares struct{ db *sqlx.DB }

func NewDeviceShares(db *sqlx.DB) deviceshare.Repository { return &deviceShares{db: db} }

const currentShareBinding = `d.id=s.binding_id AND d.device_id=s.device_id
	AND d.user_id=s.owner_id AND d.binding_revision=s.binding_revision`

type shareBinding struct {
	ID       int64 `db:"id"`
	Owner    int64 `db:"user_id"`
	Revision int64 `db:"binding_revision"`
}

func readShareBinding(ctx context.Context, tx *sqlx.Tx, device string) (shareBinding, error) {
	var binding shareBinding
	err := tx.GetContext(ctx, &binding,
		`SELECT id,user_id,binding_revision FROM device_bind WHERE device_id=? AND user_id>0 FOR UPDATE`, device)
	return binding, err
}

func activeShareAccounts(ctx context.Context, tx *sqlx.Tx, users ...int64) error {
	// Lock active accounts before mutating any invitation. Disabling an account
	// locks the account before deleting its invitations and claimed shares.
	for _, user := range users {
		var status int
		err := tx.GetContext(ctx, &status, `SELECT status FROM users WHERE id=? FOR SHARE`, user)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && status != 1) {
			return deviceshare.ErrUnavailable
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *deviceShares) CreateInvite(ctx context.Context, user int64, device string, digest deviceshare.Digest, seconds int64) (deviceshare.Invite, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return deviceshare.Invite{}, err
	}
	defer tx.Rollback()
	binding, err := readShareBinding(ctx, tx, device)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && binding.Owner != user) {
		return deviceshare.Invite{}, deviceshare.ErrForbidden
	}
	if err != nil {
		return deviceshare.Invite{}, err
	}
	if err := activeShareAccounts(ctx, tx, user); err != nil {
		return deviceshare.Invite{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_shares WHERE device_id=? AND claimed_by IS NULL AND expires_at<=UNIX_TIMESTAMP()`, device); err != nil {
		return deviceshare.Invite{}, err
	}
	var invite deviceshare.Invite
	if err := tx.GetContext(ctx, &invite.ExpiresAt, `SELECT UNIX_TIMESTAMP()+?`, seconds); err != nil {
		return deviceshare.Invite{}, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO device_shares
		(token_digest,binding_id,binding_revision,device_id,owner_id,expires_at)
		VALUES (?,?,?,?,?,?)`, digest[:], binding.ID, binding.Revision, device, user, invite.ExpiresAt)
	if err != nil {
		return deviceshare.Invite{}, err
	}
	invite.ID, err = res.LastInsertId()
	if err != nil {
		return deviceshare.Invite{}, err
	}
	return invite, tx.Commit()
}

func (s *deviceShares) PreviewInvite(ctx context.Context, user int64, digest deviceshare.Digest) (deviceshare.Preview, error) {
	var preview deviceshare.Preview
	err := s.db.GetContext(ctx, &preview, `SELECT d.device_name,s.expires_at
		FROM device_shares s JOIN device_bind d ON `+currentShareBinding+`
		JOIN users owner ON owner.id=s.owner_id AND owner.status=1
		JOIN users recipient ON recipient.id=? AND recipient.status=1
		WHERE s.token_digest=? AND s.owner_id<>recipient.id AND
		((s.claimed_by IS NULL AND s.expires_at>UNIX_TIMESTAMP()) OR s.claimed_by=recipient.id)`, user, digest[:])
	if errors.Is(err, sql.ErrNoRows) {
		err = deviceshare.ErrUnavailable
	}
	return preview, err
}

func (s *deviceShares) ClaimInvite(ctx context.Context, user int64, digest deviceshare.Digest) (int64, string, bool, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, "", false, err
	}
	defer tx.Rollback()

	// Discover the device before locking. After taking the binding lock, read
	// the invitation again with a locking read, which sees concurrent claims.
	var device string
	err = tx.GetContext(ctx, &device, `SELECT device_id FROM device_shares WHERE token_digest=?`, digest[:])
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, deviceshare.ErrUnavailable
	}
	if err != nil {
		return 0, "", false, err
	}
	binding, err := readShareBinding(ctx, tx, device)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, deviceshare.ErrUnavailable
	}
	if err != nil {
		return 0, "", false, err
	}
	if binding.Owner == user {
		return 0, "", false, deviceshare.ErrForbidden
	}
	if err := activeShareAccounts(ctx, tx, binding.Owner, user); err != nil {
		return 0, "", false, err
	}
	var invite struct {
		ID        int64         `db:"id"`
		ClaimedBy sql.NullInt64 `db:"claimed_by"`
	}
	err = tx.GetContext(ctx, &invite, `SELECT id,claimed_by FROM device_shares
		WHERE token_digest=? AND binding_id=? AND binding_revision=? AND owner_id=? FOR UPDATE`,
		digest[:], binding.ID, binding.Revision, binding.Owner)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, deviceshare.ErrUnavailable
	}
	if err != nil {
		return 0, "", false, err
	}
	if invite.ClaimedBy.Valid {
		if invite.ClaimedBy.Int64 != user {
			return 0, "", false, deviceshare.ErrUnavailable
		}
		return invite.ID, device, false, nil
	}
	res, err := tx.ExecContext(ctx, `UPDATE device_shares SET claimed_by=?,claimed_at=UTC_TIMESTAMP(6) WHERE id=? AND expires_at>UNIX_TIMESTAMP()`, user, invite.ID)
	var duplicate *driver.MySQLError
	if errors.As(err, &duplicate) && duplicate.Number == 1062 {
		return 0, "", false, deviceshare.ErrAlreadyShared
	}
	if err != nil {
		return 0, "", false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return 0, "", false, err
		}
		return 0, "", false, deviceshare.ErrUnavailable
	}
	err = tx.Commit()
	return invite.ID, device, err == nil, err
}

func (s *deviceShares) ManageDevice(ctx context.Context, owner int64, device string) ([]deviceshare.ManagedShare, error) {
	rows, err := s.db.QueryxContext(ctx, `SELECT s.id,s.expires_at,s.claimed_by IS NOT NULL,u.email
		FROM device_bind d
		LEFT JOIN device_shares s ON `+currentShareBinding+`
			AND (s.claimed_by IS NOT NULL OR s.expires_at>UNIX_TIMESTAMP())
		LEFT JOIN users u ON u.id=s.claimed_by
		WHERE d.device_id=? AND d.user_id=? ORDER BY s.id DESC`, device, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]deviceshare.ManagedShare, 0)
	found := false
	for rows.Next() {
		found = true
		var id, expires sql.NullInt64
		var claimed bool
		var email sql.NullString
		if err := rows.Scan(&id, &expires, &claimed, &email); err != nil {
			return nil, err
		}
		if id.Valid {
			result = append(result, deviceshare.ManagedShare{ID: id.Int64, ExpiresAt: expires.Int64, Claimed: claimed, RecipientEmail: email.String})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, deviceshare.ErrForbidden
	}
	return result, nil
}

func (s *deviceShares) CancelInvite(ctx context.Context, owner, id int64) error {
	// An invitation claimed ahead of cancellation becomes a grant and must
	// be explicitly revoked, so a stale management view cannot revoke it.
	result, err := s.db.ExecContext(ctx, `DELETE FROM device_shares WHERE id=? AND owner_id=? AND claimed_by IS NULL`, id, owner)
	if err != nil {
		return err
	}
	return requireDeletedShare(result)
}

func (s *deviceShares) RevokeShare(ctx context.Context, owner, id int64) (string, error) {
	return s.invalidateShare(ctx, `id=? AND owner_id=? AND claimed_by IS NOT NULL`, id, owner)
}

func (s *deviceShares) LeaveShare(ctx context.Context, recipient, id int64) (string, error) {
	return s.invalidateShare(ctx, `id=? AND claimed_by=?`, id, recipient)
}

func (s *deviceShares) invalidateShare(ctx context.Context, predicate string, id, user int64) (string, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	devices, err := invalidateDeviceSharesTx(ctx, tx, predicate, id, user)
	if err != nil {
		return "", err
	}
	if len(devices) != 1 {
		return "", deviceshare.ErrUnavailable
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return devices[0], nil
}

func requireDeletedShare(result sql.Result) error {
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return deviceshare.ErrUnavailable
	}
	return err
}

func (s *deviceShares) ReceivedDevices(ctx context.Context, recipient int64) ([]deviceshare.Device, error) {
	result := make([]deviceshare.Device, 0)
	err := s.db.SelectContext(ctx, &result, `SELECT s.id,d.device_id,d.device_name,p.profile AS raw_profile FROM device_shares s
		JOIN device_bind d ON `+currentShareBinding+`
		JOIN users owner ON owner.id=s.owner_id AND owner.status=1
		JOIN users recipient ON recipient.id=s.claimed_by AND recipient.status=1
		LEFT JOIN device_profile p ON p.device_id=d.device_id
 WHERE s.claimed_by=? ORDER BY s.id DESC`, recipient)
	return result, err
}

func InvalidateDeviceSharesForUserTx(ctx context.Context, tx *sqlx.Tx, user int64) ([]string, error) {
	owned, err := invalidateDeviceSharesTx(ctx, tx, "owner_id=?", user)
	if err != nil {
		return nil, err
	}
	received, err := invalidateDeviceSharesTx(ctx, tx, "claimed_by=?", user)
	return append(owned, received...), err
}

// Lock the grants before recording their invalidation. Room creation holds a
// shared lock on its grant, so it either commits before this write or sees the
// grant gone. The caller commits the event together with the access change.
func invalidateDeviceSharesTx(ctx context.Context, tx *sqlx.Tx, predicate string, args ...any) ([]string, error) {
	var grants []struct {
		Device  string `db:"device_id"`
		Claimed bool   `db:"claimed"`
	}
	if err := tx.SelectContext(ctx, &grants, `SELECT device_id,claimed_by IS NOT NULL AS claimed FROM device_shares WHERE `+predicate+` FOR UPDATE`, args...); err != nil {
		return nil, err
	}
	if len(grants) > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_share_invalidations (share_id,invalidated_at)
			SELECT s.id,CURRENT_TIMESTAMP(6) FROM device_shares s WHERE s.claimed_by IS NOT NULL AND (`+predicate+`)
			AND EXISTS (SELECT 1 FROM voip_shared_rooms r WHERE r.share_id=s.id AND r.ended_at IS NULL FOR SHARE)`, args...); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM device_shares WHERE `+predicate, args...); err != nil {
		return nil, err
	}
	var devices []string
	for _, g := range grants {
		if g.Claimed {
			devices = append(devices, g.Device)
		}
	}
	return devices, nil
}

// lockDeviceShare checks a grant in the same transaction as a device operation.
// Callers already hold the binding lock. Revocation waits for operations that
// have locked the grant and excludes every later operation.
func lockDeviceShare(ctx context.Context, tx *sqlx.Tx, device string, user int64) (bool, error) {
	id, err := lockingDeviceShareID(ctx, tx, device, user)
	return id > 0, err
}

func lockingDeviceShareID(ctx context.Context, tx *sqlx.Tx, device string, user int64) (int64, error) {
	return deviceShareID(ctx, tx, device, user, "FOR SHARE OF s")
}

func deviceShareID(ctx context.Context, tx *sqlx.Tx, device string, user int64, lock string) (int64, error) {
	var id int64
	err := tx.GetContext(ctx, &id, `SELECT s.id FROM device_shares s
		JOIN device_bind d ON `+currentShareBinding+`
		JOIN users owner ON owner.id=s.owner_id AND owner.status=1
		JOIN users recipient ON recipient.id=s.claimed_by AND recipient.status=1
		WHERE s.device_id=? AND s.claimed_by=? `+lock, device, user)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// DeviceAccess is the MySQL adapter for device-scoped operations whose effects
// are completed in a separate service. It never returns another account's ID.
type DeviceAccess struct{ db *sqlx.DB }

func NewDeviceAccess(db *sqlx.DB) DeviceAccess { return DeviceAccess{db: db} }

func (s DeviceAccess) IsDeviceBound(ctx context.Context, device string) (bool, error) {
	var bound bool
	err := s.db.GetContext(ctx, &bound, `SELECT EXISTS(
		SELECT 1 FROM device_bind WHERE device_id=? AND user_id>0
	)`, device)
	return bound, err
}

func (s DeviceAccess) IsDeviceOwner(ctx context.Context, device string, user int64) (bool, error) {
	var owner bool
	err := s.db.GetContext(ctx, &owner, `SELECT EXISTS(
		SELECT 1 FROM device_bind WHERE device_id=? AND user_id=? AND user_id>0
	)`, device, user)
	return owner, err
}

func (s DeviceAccess) CanOperateDevice(ctx context.Context, device string, user int64) (bool, error) {
	var allowed bool
	err := s.db.GetContext(ctx, &allowed, `SELECT EXISTS(
		SELECT 1 FROM device_bind d WHERE d.device_id=? AND d.user_id=?
		UNION ALL
		SELECT 1 FROM device_shares s
		JOIN device_bind d ON `+currentShareBinding+`
		JOIN users owner ON owner.id=s.owner_id AND owner.status=1
		JOIN users recipient ON recipient.id=s.claimed_by AND recipient.status=1
		WHERE s.device_id=? AND s.claimed_by=?
	)`, device, user, device, user)
	return allowed, err
}

// ActiveContactShare returns the exact grant used to read contacts for a binding.
func (s DeviceAccess) ActiveContactShare(ctx context.Context, device string, user, binding, revision int64) (int64, error) {
	var id int64
	err := s.db.GetContext(ctx, &id, `SELECT COALESCE(MAX(s.id),0)
		FROM device_shares s
		JOIN device_bind d ON `+currentShareBinding+`
		JOIN users owner ON owner.id=s.owner_id AND owner.status=1
		JOIN users recipient ON recipient.id=s.claimed_by AND recipient.status=1
		WHERE s.device_id=? AND s.claimed_by=? AND d.id=? AND d.binding_revision=?`, device, user, binding, revision)
	return id, err
}

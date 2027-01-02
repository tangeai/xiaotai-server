package adminmysql

import (
	"context"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/admin"
	mysqlstore "thing-connect/internal/store/mysql"
)

type UserStatusStore struct{ DB *sqlx.DB }

func (s UserStatusStore) CommitUserStatus(ctx context.Context, id int64, expected, status int8, audit admin.AuditEvent) ([]string, error) {
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE users SET status=?,disabled_at=IF(?=0,NOW(),NULL),auth_revision=auth_revision+1 WHERE id=? AND status=?`, status, status, id, expected)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, admin.ErrConflict
	}
	var devices []string
	if status == 0 {
		if err := tx.SelectContext(ctx, &devices, `SELECT device_id FROM device_bind WHERE user_id=?`, id); err != nil {
			return nil, err
		}
		shared, err := mysqlstore.InvalidateDeviceSharesForUserTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		devices = append(devices, shared...)
	}
	if err := insertAuditTx(ctx, tx, audit); err != nil {
		return nil, err
	}
	return devices, tx.Commit()
}

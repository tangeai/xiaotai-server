package mysql

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/devicewatch"
)

type deviceWatch struct{ db *sqlx.DB }

func NewDeviceWatch(db *sqlx.DB) devicewatch.Store { return &deviceWatch{db: db} }

// Read the binding, active accounts and share in one statement so every
// credential uses a consistent authorization snapshot.
func (s *deviceWatch) Open(ctx context.Context, device string, viewer int64) (devicewatch.Credential, error) {
	var result devicewatch.Credential
	err := s.db.QueryRowContext(ctx, `SELECT d.device_id,d.user_id = viewer.id, d.binding_revision, d.device_name, p.device_key
		FROM device_bind d
		JOIN device_pool p ON p.device_id=d.device_id
		JOIN users owner ON owner.id=d.user_id AND owner.status=1
		JOIN users viewer ON viewer.id=? AND viewer.status=1
		WHERE d.device_id=? AND d.user_id>0 AND (viewer.id=d.user_id OR EXISTS (
		  SELECT 1 FROM device_shares s WHERE `+currentShareBinding+` AND s.claimed_by=viewer.id
		))`, viewer, device).Scan(&result.DeviceID, &result.IsOwner, &result.BindingRevision, &result.DeviceName, &result.DeviceKey)
	if errors.Is(err, sql.ErrNoRows) {
		return devicewatch.Credential{}, devicewatch.ErrDenied
	}
	return result, err
}

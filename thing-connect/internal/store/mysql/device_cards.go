package mysql

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/ai"
	"thing-connect/internal/recognition"
)

// Exact device IDs and expected grant IDs are also matched by the caller.
// Both domains read access and state in the same consistent statement.
const cardAccess = ` FROM device_bind d
 JOIN users viewer ON viewer.id=? AND viewer.status=1
 JOIN users owner ON owner.id=d.user_id AND owner.status=1
 LEFT JOIN device_shares s ON ` + currentShareBinding + ` AND s.claimed_by=viewer.id `
const cardFilter = ` WHERE d.device_id IN (?) AND (d.user_id=viewer.id OR s.id IS NOT NULL)`
const cardColumns = `SELECT d.device_id,IF(d.user_id=viewer.id,0,COALESCE(s.id,0)) AS share_id,`

func (s DeviceAccess) DeviceRolesForViewer(ctx context.Context, user int64, ids []string) (map[string]ai.DeviceRoleSelection, error) {
	var rows []struct {
		Device string `db:"device_id"`
		ai.DeviceRoleSelection
	}
	query, args, err := sqlx.In(cardColumns+`d.id AS binding_id,d.binding_revision,
 COALESCE(r.role_id,'') AS role_id,COALESCE(r.use_default,FALSE) AS use_default`+cardAccess+`
 LEFT JOIN ai_device_role r ON r.device_id=d.device_id AND r.user_id=d.user_id AND r.binding_revision=d.binding_revision
 LEFT JOIN ai_user_role u ON u.user_id=d.user_id AND u.role_id=r.role_id AND NOT u.deleting`+cardFilter+`
 AND (r.role_id IS NULL OR r.role_id='' OR r.use_default OR u.role_id IS NOT NULL)`, user, ids)
	if err != nil {
		return nil, err
	}
	if err = s.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make(map[string]ai.DeviceRoleSelection, len(rows))
	for _, row := range rows {
		out[row.Device] = row.DeviceRoleSelection
	}
	return out, nil
}

func (s *RecognitionStore) CardPolicies(ctx context.Context, user int64, ids []string) (map[string]recognition.CardPolicy, error) {
	var rows []struct {
		Device string         `db:"device_id"`
		Share  int64          `db:"share_id"`
		Policy sql.NullString `db:"policy"`
	}
	query, args, err := sqlx.In(cardColumns+`r.policy`+cardAccess+`
 LEFT JOIN recognition_device r ON r.device_id=d.device_id AND r.bind_id=CONCAT(d.id,':',d.binding_revision)`+cardFilter, user, ids)
	if err != nil {
		return nil, err
	}
	if err = s.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make(map[string]recognition.CardPolicy, len(rows))
	for _, row := range rows {
		p := recognition.DefaultPolicy()
		if row.Policy.Valid && json.Unmarshal([]byte(row.Policy.String), &p) != nil {
			continue
		}
		out[row.Device] = recognition.CardPolicy{Share: row.Share, Enabled: p.Enabled}
	}
	return out, nil
}

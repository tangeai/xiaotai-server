package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/playercontrols"
)

type playerControls struct{ db *sqlx.DB }

func NewPlayerControls(db *sqlx.DB) playercontrols.Store { return &playerControls{db} }

func (s *playerControls) Override(ctx context.Context, id string, revision int64) (json.RawMessage, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, "SELECT config_json FROM device_player_controls WHERE device_id=? AND binding_revision=?", id, revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return raw, err
}

func (s *playerControls) ReplaceOwned(ctx context.Context, id string, user int64, raw json.RawMessage) error {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b, err := readShareBinding(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && b.Owner != user {
		return playercontrols.ErrDenied
	}
	if err != nil {
		return err
	}
	if err = activeShareAccounts(ctx, tx, user); errors.Is(err, deviceshare.ErrUnavailable) {
		return playercontrols.ErrDenied
	}
	if err != nil {
		return err
	}
	if raw == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM device_player_controls WHERE device_id=? AND binding_revision=?", id, b.Revision)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO device_player_controls(device_id,binding_revision,owner_id,config_json) VALUES(?,?,?,?)
 ON DUPLICATE KEY UPDATE owner_id=VALUES(owner_id),config_json=VALUES(config_json),updated_at=CURRENT_TIMESTAMP`, id, b.Revision, user, raw)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

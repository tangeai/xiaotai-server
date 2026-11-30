package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/ota"
)

type OTAStore struct{ db *sqlx.DB }

func NewOTAStore(db *sqlx.DB) *OTAStore { return &OTAStore{db} }

const OTAReleaseColumns = `board_model,chip_model,hw_rev,id,board_id,version,min_from_version,
 download_url,file_size,sha256,signature,force_upgrade,changelog,publish_status,allowlist_device_ids,revision`

type OTAReleaseRow struct {
	ota.Release
	AllowlistJSON []byte `db:"allowlist_device_ids"`
}

func (row OTAReleaseRow) Decode() (ota.Release, error) {
	err := json.Unmarshal(row.AllowlistJSON, &row.Allowlist)
	return row.Release, err
}

type bindingQuery interface {
	GetContext(context.Context, any, string, ...any) error
}

func requireOTABinding(ctx context.Context, q bindingQuery, id string, lock bool) error {
	query := "SELECT user_id FROM device_bind WHERE device_id=?"
	if lock {
		query += " FOR UPDATE"
	}
	var owner int64
	err := q.GetContext(ctx, &owner, query, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner == 0) {
		return ota.ErrUnbound
	}
	return err
}

func (s *OTAStore) RequireBound(ctx context.Context, id string) error {
	return requireOTABinding(ctx, s.db, id, false)
}

func (s *OTAStore) CheckCandidates(ctx context.Context, id string, q ota.CheckInput) ([]ota.Release, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = requireOTABinding(ctx, tx, id, true); err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO device_ota_state (device_id,board_model,chip_model,hw_rev,current_version,last_check_at) VALUES(?,?,?,?,?,NOW(6))
 ON DUPLICATE KEY UPDATE board_model=VALUES(board_model),
  chip_model=VALUES(chip_model), hw_rev=VALUES(hw_rev),current_version=VALUES(current_version),last_check_at=VALUES(last_check_at)`, id, q.BoardModel, q.ChipModel, q.HWRev, q.FirmwareVersion)
	if err != nil {
		return nil, err
	}
	var rows []OTAReleaseRow
	err = tx.SelectContext(ctx, &rows, "SELECT "+OTAReleaseColumns+" FROM ota_firmware_releases WHERE board_model=? AND chip_model=? AND hw_rev IN (?,'') AND publish_status IN ('canary','published')", q.BoardModel, q.ChipModel, q.HWRev)
	if err != nil {
		return nil, err
	}
	releases := make([]ota.Release, 0, len(rows))
	for _, row := range rows {
		release, e := row.Decode()
		if e != nil {
			return nil, e
		}
		releases = append(releases, release)
	}
	return releases, tx.Commit()
}

func (s *OTAStore) RecordStatus(ctx context.Context, id string, r ota.StatusReport) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = requireOTABinding(ctx, tx, id, true); err != nil {
		return err
	}
	var previous ota.StatusReport
	err = tx.GetContext(ctx, &previous, "SELECT COALESCE(target_release_id,'') release_id,target_version,status,progress FROM device_ota_state WHERE device_id=? FOR UPDATE", id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && !r.Advances(previous) {
		return tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO device_ota_state (device_id,board_model,chip_model,hw_rev,current_version,target_release_id,target_version,status,progress,error_code,error_message,last_report_at) VALUES(?,?,?,?,?,NULLIF(?,''),?,?,?,?,?,NOW(6))
 ON DUPLICATE KEY UPDATE board_model=VALUES(board_model),
 chip_model=VALUES(chip_model),hw_rev=VALUES(hw_rev),current_version=VALUES(current_version),
 target_release_id=VALUES(target_release_id),target_version=VALUES(target_version),status=VALUES(status),progress=VALUES(progress),
 error_code=VALUES(error_code),error_message=VALUES(error_message),last_report_at=VALUES(last_report_at)`, id, r.BoardModel, r.ChipModel, r.HWRev, r.CurrentVersion, r.ReleaseID, r.TargetVersion, r.Status, r.Progress, r.ErrorCode, r.ErrorMessage)
	if err != nil {
		return err
	}
	return tx.Commit()
}

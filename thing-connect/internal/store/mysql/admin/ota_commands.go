package adminmysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/admin"
	"thing-connect/internal/ota"
	store "thing-connect/internal/store/mysql"
)

type OTACommands struct{ db *sqlx.DB }

func NewOTACommands(db *sqlx.DB) *OTACommands { return &OTACommands{db} }
func otaWhere(q admin.OTAFilter, status string) (string, []any) {
	var clauses []string
	var args []any
	for _, f := range []struct{ column, value string }{{"board_model", q.Board}, {"chip_model", q.Chip}, {status, q.Status}} {
		if f.value != "" {
			clauses = append(clauses, f.column+"=?")
			args = append(args, f.value)
		}
	}
	if len(args) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func (s *OTACommands) Releases(ctx context.Context, q admin.OTAFilter) ([]ota.Release, int, error) {
	where, args := otaWhere(q, "publish_status")
	var total int
	if err := s.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM ota_firmware_releases"+where, args...); err != nil {
		return nil, 0, err
	}
	var rows []store.OTAReleaseRow
	err := s.db.SelectContext(ctx, &rows, "SELECT "+store.OTAReleaseColumns+" FROM ota_firmware_releases"+where+" ORDER BY updated_at DESC,id LIMIT ? OFFSET ?", append(args, q.Size, (q.Page-1)*q.Size)...)
	if err != nil {
		return nil, 0, err
	}
	result := make([]ota.Release, 0, len(rows))
	for _, row := range rows {
		r, err := row.Decode()
		if err != nil {
			return nil, 0, err
		}
		result = append(result, r)
	}
	return result, total, nil
}

func (s *OTACommands) Devices(ctx context.Context, q admin.OTAFilter) ([]ota.DeviceState, int, error) {
	where, args := otaWhere(q, "status")
	var total int
	if err := s.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM device_ota_state"+where, args...); err != nil {
		return nil, 0, err
	}
	rows := []ota.DeviceState{}
	err := s.db.SelectContext(ctx, &rows, "SELECT device_id,board_model,chip_model,hw_rev,firmware_family,current_version,current_build_number,target_build_number,COALESCE(target_release_id,'') release_id,target_version,status,progress,error_code,error_message,last_check_at,last_report_at FROM device_ota_state"+where+" ORDER BY updated_at DESC,device_id LIMIT ? OFFSET ?", append(args, q.Size, (q.Page-1)*q.Size)...)
	return rows, total, err
}

func (s *OTACommands) write(ctx context.Context, a admin.AuditEvent, query string, args ...any) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var result sql.Result
	result, err = tx.ExecContext(ctx, query, args...)
	if err != nil {
		return boardWriteError(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return admin.ErrConflict
	}
	if err = insertAuditTx(ctx, tx, a); err != nil {
		return err
	}
	return tx.Commit()
}

func metadata(r ota.Release) []any {
	ids, _ := json.Marshal(r.Allowlist)
	return []any{r.BoardID, r.BoardModel, r.ChipModel, r.HWRev, r.FirmwareFamily, r.FirmwareVersion, r.BuildNumber, r.MinFromVersion, r.DownloadURL, r.Size, r.SHA256, r.Signature, r.Force, r.Changelog, string(ids)}
}

func (s *OTACommands) Create(ctx context.Context, r ota.Release, a admin.AuditEvent) error {
	return s.write(ctx, a, `INSERT INTO ota_firmware_releases (board_id,board_model,chip_model,hw_rev,firmware_family,version,build_number,min_from_version,download_url,file_size,sha256,signature,force_upgrade,changelog,allowlist_device_ids,id,created_by,updated_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, append(metadata(r), r.ID, a.AdminUserID, a.AdminUserID)...)
}

func (s *OTACommands) UpdateDraft(ctx context.Context, r ota.Release, rev int64, a admin.AuditEvent) error {
	return s.write(ctx, a, `UPDATE ota_firmware_releases SET board_id=?,board_model=?,chip_model=?,hw_rev=?,firmware_family=?,version=?,build_number=?,min_from_version=?,download_url=?,file_size=?,sha256=?,signature=?,force_upgrade=?,changelog=?,allowlist_device_ids=?,updated_by=?,revision=revision+1 WHERE id=? AND revision=? AND publish_status='draft'`, append(metadata(r), a.AdminUserID, r.ID, rev)...)
}

// ReleaseFamily reads the same revision subsequently required by SetStatus.
func (s *OTACommands) ReleaseFamily(ctx context.Context, id string, rev int64) (string, error) {
	var family string
	err := s.db.GetContext(ctx, &family, "SELECT firmware_family FROM ota_firmware_releases WHERE id=? AND revision=?", id, rev)
	if errors.Is(err, sql.ErrNoRows) {
		return "", admin.ErrConflict
	}
	return family, err
}

func (s *OTACommands) SetStatus(ctx context.Context, id, status string, rev int64, a admin.AuditEvent) error {
	return s.write(ctx, a, `UPDATE ota_firmware_releases SET publish_status=?,published_at=IF(? IN ('published','canary'),NOW(6),published_at),updated_by=?,revision=revision+1 WHERE id=? AND revision=? AND (?<>'canary' OR JSON_LENGTH(allowlist_device_ids)>0)`, status, status, a.AdminUserID, id, rev, status)
}

func (s *OTACommands) Delete(ctx context.Context, id string, rev int64, a admin.AuditEvent) error {
	return s.write(ctx, a, `DELETE FROM ota_firmware_releases WHERE id=? AND revision=? AND publish_status IN ('offline','draft')`, id, rev)
}

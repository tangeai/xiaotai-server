package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"thing-connect/internal/model"
	"thing-connect/internal/service"
	"thing-connect/internal/store"
)

type userStore struct{ db *sqlx.DB }

func NewUserStore(db *sqlx.DB) *userStore { return &userStore{db} }

var (
	_ store.UserStore        = (*userStore)(nil)
	_ service.PhoneUserStore = (*userStore)(nil)
)

func (s *userStore) UserAuthState(ctx context.Context, id int64) (int8, int64, error) {
	var status int8
	var revision int64
	err := s.db.QueryRowContext(ctx, "SELECT status,auth_revision FROM users WHERE id=?", id).Scan(&status, &revision)
	return status, revision, err
}

func (s *userStore) GetUserByEmail(ctx context.Context, email string) (*model.User, error) {
	var u model.User
	err := s.db.GetContext(ctx, &u, `SELECT u.id,u.email,u.password,u.bind_quota,u.status,u.disabled_at,u.auth_revision,u.created_at,u.updated_at,COALESCE(c.registration_ip,'') registration_ip,COALESCE(c.last_login_ip,'') last_login_ip,c.last_login_at FROM users u LEFT JOIN user_connection c ON c.user_id=u.id WHERE u.email=?`, email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // absence is the UserStore lookup contract
	}
	if err != nil {
		return nil, fmt.Errorf("userStore.GetUserByEmail: %w", err)
	}
	return &u, nil
}

func (s *userStore) CreateUser(ctx context.Context, email, passwordHash string, bindQuota int, registrationIP string) (int64, error) {
	id, err := s.createUser(ctx, &email, nil, passwordHash, bindQuota, registrationIP)
	var duplicate *mysql.MySQLError
	if errors.As(err, &duplicate) && duplicate.Number == 1062 {
		return 0, service.ErrUserExists
	}
	return id, err
}

func (s *userStore) CreatePhoneUser(ctx context.Context, phone, passwordHash string, bindQuota int, registrationIP string) (int64, error) {
	id, err := s.createUser(ctx, nil, &phone, passwordHash, bindQuota, registrationIP)
	var duplicate *mysql.MySQLError
	if errors.As(err, &duplicate) && duplicate.Number == 1062 {
		return 0, service.ErrPhoneExists
	}
	if err != nil {
		return 0, errors.New("create phone user failed")
	}
	return id, nil
}

func (s *userStore) createUser(ctx context.Context, email, phone *string, passwordHash string, bindQuota int, registrationIP string) (int64, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("userStore.CreateUser begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // Commit or cancellation can already finish the transaction.
	res, err := tx.ExecContext(ctx, `INSERT INTO users (email,phone,password,bind_quota) VALUES (?,?,?,?)`, email, phone, passwordHash, bindQuota)
	if err != nil {
		return 0, fmt.Errorf("userStore.CreateUser: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("userStore.CreateUser id: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO user_connection (user_id,registration_ip) VALUES (?,?)`, id, registrationIP); err != nil {
		return 0, fmt.Errorf("userStore.CreateUser IP: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("userStore.CreateUser commit: %w", err)
	}
	return id, nil
}

func (s *userStore) PhoneUser(ctx context.Context, phone string) (*service.PhoneUser, error) {
	var user service.PhoneUser
	err := s.db.GetContext(ctx, &user, `SELECT id,password,status,auth_revision FROM users WHERE phone=?`, phone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // Lookup contract uses nil for an absent row.
	}
	if err != nil {
		return nil, errors.New("read phone user failed")
	}
	return &user, nil
}

func (s *userStore) ResetPhoneUserPassword(ctx context.Context, id, revision int64, passwordHash string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE users SET password=?,auth_revision=auth_revision+1 WHERE id=? AND auth_revision=? AND status=1 AND phone IS NOT NULL`, passwordHash, id, revision)
	if err != nil {
		return false, err
	}
	updated, err := result.RowsAffected()
	return updated == 1, err
}

func (s *userStore) ResetEmailUserPassword(ctx context.Context, userID, revision int64, passwordHash string) (bool, error) {
	result, err := s.db.ExecContext(ctx,
		`UPDATE users SET password=?,auth_revision=auth_revision+1 WHERE id=? AND auth_revision=? AND status=1 AND email IS NOT NULL`, passwordHash, userID, revision)
	if err != nil {
		return false, err
	}
	updated, err := result.RowsAffected()
	return updated == 1, err
}

func (s *userStore) GetQuota(ctx context.Context, userID int64) (int, error) {
	var q int
	if err := s.db.GetContext(ctx, &q,
		`SELECT bind_quota FROM users WHERE id=?`, userID); err != nil {
		return 0, fmt.Errorf("userStore.GetQuota: %w", err)
	}
	return q, nil
}

func (s *userStore) GetDeviceList(ctx context.Context, userID int64) ([]model.UserDeviceRow, error) {
	var rows []model.UserDeviceRow
	err := s.db.SelectContext(ctx, &rows, `
		SELECT db.device_id,
		       db.device_name,
		       1 AS status,
		       db.mac,
		       DATE_FORMAT(db.bind_time,'%Y-%m-%dT%T') AS bind_time,
		       dmp.profile AS profiles
		FROM device_bind db
		LEFT JOIN device_profile dmp ON dmp.device_id = db.device_id
		WHERE db.user_id=?
		ORDER BY db.bind_time DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("userStore.GetDeviceList: %w", err)
	}
	return rows, nil
}

func (s *userStore) UpdateDeviceName(
	ctx context.Context, userID int64, deviceID, deviceName string,
) (bool, error) {
	// A repeated save is successful when the binding still belongs to this user.
	// Lock the binding so an unbind/rebind cannot slip between ownership and save.
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("userStore.UpdateDeviceName begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // Commit or cancellation may already finish it.
	var binding struct {
		Owner int64  `db:"user_id"`
		Name  string `db:"device_name"`
	}
	err = tx.GetContext(ctx, &binding, `SELECT user_id,device_name FROM device_bind WHERE device_id=? AND user_id>0 FOR UPDATE`, deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("userStore.UpdateDeviceName binding: %w", err)
	}
	if binding.Owner != userID {
		allowed, err := lockDeviceShare(ctx, tx, deviceID, userID)
		if err != nil || !allowed {
			return false, err
		}
	}
	if binding.Name != deviceName {
		if _, err := tx.ExecContext(ctx, `UPDATE device_bind SET device_name=? WHERE device_id=? AND user_id=?`, deviceName, deviceID, binding.Owner); err != nil {
			return false, fmt.Errorf("userStore.UpdateDeviceName: %w", err)
		}
		// Only peers inheriting this name need to reload their contact cache.
		_, err = tx.ExecContext(ctx, `INSERT INTO voip_remark_outbox(device_id,peer_id,contact_type)
            SELECT device_id_b,device_id_a,'device' FROM call_contact
              WHERE device_id_a=? AND user_id_a=? AND status=1 AND remark_b=''
            UNION ALL SELECT device_id_a,device_id_b,'device' FROM call_contact
              WHERE device_id_b=? AND user_id_b=? AND status=1 AND remark_a=''`, deviceID, binding.Owner, deviceID, binding.Owner)
		if err != nil {
			return false, fmt.Errorf("queue contact name update: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("userStore.UpdateDeviceName commit: %w", err)
	}
	return true, nil
}

func (s *userStore) RecordLogin(ctx context.Context, userID int64, ip string, at time.Time) error {
	// Keep time.Time: the driver writes cfg.Loc wall time, matching existing GREATEST comparisons.
	_, err := s.db.ExecContext(ctx, `INSERT INTO user_connection (user_id,last_login_ip,last_login_at) VALUES (?,?,?)
 ON DUPLICATE KEY UPDATE last_login_ip=IF(last_login_at IS NULL OR VALUES(last_login_at)>=last_login_at,VALUES(last_login_ip),last_login_ip),last_login_at=GREATEST(COALESCE(last_login_at,VALUES(last_login_at)),VALUES(last_login_at))`, userID, ip, at)
	return err
}

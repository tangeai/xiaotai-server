// Package adminmysql contains MySQL adapters for ports owned by the Admin
// business modules.
package adminmysql

import (
	"context"

	"github.com/jmoiron/sqlx"

	adminapp "thing-connect/internal/admin"
)

func insertAuditTx(ctx context.Context, tx *sqlx.Tx, event adminapp.AuditEvent) error {
	success := 0
	if event.Success {
		success = 1
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO admin_audit_log
		(admin_user_id,role_codes,request_id,method,path,http_status,latency_ms,action,resource_type,resource_id,reason,before_value,after_value,client_ip,user_agent,success,error_message)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		event.AdminUserID, event.RoleCodes, event.RequestID, event.Method, event.Path,
		event.HTTPStatus, event.LatencyMS, event.Action, event.Resource, event.ResourceID,
		event.Reason, nullableText(event.Before), nullableText(event.After), event.ClientIP,
		event.UserAgent, success, event.Error)
	return err
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

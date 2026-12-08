package mysql

import (
	"context"
	"testing"
	"time"

	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestSMSRecoveryReportsRemainingBacklogAfterSuccessfulWrite(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const mask = "199****7889"
	defer db.Exec("DELETE FROM sms_delivery_log WHERE phone_mask=?", mask)
	if _, err := db.ExecContext(ctx, `INSERT INTO sms_delivery_log (requested_at_ms,phone_mask,purpose,status,reason)
		WITH RECURSIVE rows_to_recover(n) AS (
			SELECT 1 UNION ALL SELECT n+1 FROM rows_to_recover WHERE n<257
		)
		SELECT CAST(UNIX_TIMESTAMP(CURRENT_TIMESTAMP(3))*1000 AS SIGNED)-180000, ?,
			'registration', 'unconfirmed', 'processing' FROM rows_to_recover`, mask); err != nil {
		t.Fatal(err)
	}
	log := NewSMSDeliveryLog(db)
	backlog, err := log.Reconcile(ctx)
	if err != nil || backlog.Count != 1 || backlog.Oldest < 3*time.Minute || backlog.SampledUnix <= 0 {
		t.Fatalf("recovery still has stale work: %+v, err=%v", backlog, err)
	}
	backlog, err = log.Reconcile(ctx)
	if err != nil || backlog.Count != 0 || backlog.Oldest != 0 {
		t.Fatalf("recovery did not clear: %+v, err=%v", backlog, err)
	}
}

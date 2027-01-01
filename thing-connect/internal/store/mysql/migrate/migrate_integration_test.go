package migrate_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestIsIgnorableDDLError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"dup column 1060", &mysql.MySQLError{Number: 1060}, true},
		{"dup key 1061", &mysql.MySQLError{Number: 1061}, true},
		{"alter denied 1142", &mysql.MySQLError{Number: 1142}, false},
		{"other mysql error", &mysql.MySQLError{Number: 1146}, false},
		{"non-mysql error", errors.New("boom"), false},
	}
	for _, test := range cases {
		if got := migrate.IsIgnorableDDLError(test.err); got != test.want {
			t.Errorf("%s: IsIgnorableDDLError = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestMigrateNewTables(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	sqlDB := testenv.OpenDBOrSkip(t, cfg)
	defer sqlDB.Close()
	resetTestSchema(t, sqlDB)
	if err := migrate.Migrate(sqlDB); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	var count int
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()
 AND table_name IN ('feature_usage_daily','admin_stats_daily_overview','admin_stats_daily_feature_usage','admin_stats_daily_hardware','admin_stats_daily_geo','admin_stats_rollup_run','admin_stats_flush_batch','admin_stats_daily_device_feature')`); err != nil || count != 8 {
		t.Fatalf("analytics and legacy tables=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics WHERE table_schema=DATABASE()
 AND index_name IN ('idx_admin_stats_overview_finalized','idx_admin_stats_feature_key_date','idx_admin_stats_hw_dim_date',
 'idx_admin_stats_geo_scope_date','idx_admin_stats_rollup_status','idx_admin_stats_rollup_lease','idx_admin_stats_flush_cleanup','idx_admin_stats_df_feature_date','idx_admin_stats_df_device_date')`); err != nil || count != 9 {
		t.Fatalf("stats indexes=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics WHERE table_schema=DATABASE()
 AND ((table_name='feature_usage_daily' AND index_name='idx_feature_usage_key_date')
 OR (table_name='device_bind_log' AND index_name='idx_bind_log_created_action')
 OR (table_name='recognition_task' AND index_name='idx_rec_task_created_charged')
 OR (table_name='call_rooms' AND index_name='idx_call_rooms_created'))`); err != nil || count != 4 {
		t.Fatalf("overview indexes=%d err=%v", count, err)
	}

	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='device_bind'`); err != nil || count == 0 {
		t.Errorf("device_bind table missing: n=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='device_bind_log'`); err != nil || count == 0 {
		t.Errorf("device_bind_log table missing: n=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='users' AND column_name='bind_quota'`); err != nil || count == 0 {
		t.Errorf("users.bind_quota column missing: n=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='voip_user_profile'`); err != nil || count == 0 {
		t.Errorf("voip_user_profile table missing: n=%d err=%v", count, err)
	}

	if err := migrate.Migrate(sqlDB); err != nil {
		t.Fatalf("Migrate (second call, idempotency check): %v", err)
	}
	if err := migrate.MigrateAdmin(sqlDB); err != nil {
		t.Fatalf("MigrateAdmin: %v", err)
	}
	if err := migrate.RequireSchemaCurrent(sqlDB); err != nil {
		t.Fatalf("RequireSchemaCurrent: %v", err)
	}
	if err := migrate.RequireAdminSchemaCurrent(sqlDB); err != nil {
		t.Fatalf("RequireAdminSchemaCurrent: %v", err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='admin_users'`); err != nil || count == 0 {
		t.Errorf("admin_users table missing: n=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM schema_migrations WHERE component IN ('core','admin')`); err != nil || count != migrate.CurrentMigrationVersions()["core"]+migrate.CurrentMigrationVersions()["admin"] {
		t.Errorf("schema_migrations entries: n=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='call_requests'`); err != nil || count != 0 {
		t.Errorf("unreleased call_requests table exists: n=%d err=%v", count, err)
	}
	for _, table := range []string{"call_rooms", "call_room_codes", "call_assignments", "call_leases", "call_outbox", "device_profile", "board_resources", "ai_role_types"} {
		if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=? AND column_name IN ('created_at','updated_at') AND is_nullable='NO'`, table); err != nil || count != 2 {
			t.Errorf("%s audit timestamps: n=%d err=%v", table, count, err)
		}
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='config_entries' AND column_name='secret_value'`); err != nil || count != 1 {
		t.Errorf("config plaintext secret column missing: n=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema=DATABASE() AND ((table_name='users' AND index_name IN ('idx_users_created','idx_users_status_created')) OR (table_name='device_bind' AND index_name IN ('idx_device_active_time','idx_device_bind_time')))`); err != nil || count < 8 {
		t.Errorf("admin list sorting indexes missing: rows=%d err=%v", count, err)
	}
	if err := sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='admin_jobs' AND column_name IN ('worker_id','lease_until')`); err != nil || count != 2 {
		t.Errorf("admin job lease columns missing: n=%d err=%v", count, err)
	}
}

func TestUpgradePreservesVoipShareCancellationAge(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	resetTestSchema(t, db)
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	// Restore the 034 schema with one row for each cancellation state.
	exec(`DROP TABLE device_share_invalidations`)
	exec(`ALTER TABLE voip_shared_rooms DROP INDEX idx_voip_shared_room_share,
		DROP INDEX idx_voip_cancel_due, DROP INDEX idx_voip_cancel_open, DROP INDEX idx_voip_cancel_expiry,
		DROP INDEX idx_voip_cancel_list, DROP INDEX idx_voip_cancel_device_receipt,
		DROP COLUMN cancel_due_at, DROP COLUMN cancel_cause, DROP COLUMN cancel_state, DROP COLUMN dispatches,
		DROP COLUMN last_dispatch_conn_at, DROP COLUMN device_rx_at, DROP COLUMN unverified_at,
		DROP COLUMN tracking_closed_at, DROP COLUMN close_reason`)
	exec(`DELETE FROM schema_migrations WHERE component='core' AND version >= 35`)
	exec(`INSERT INTO users(id,email,password) VALUES (701,'owner@migration.test','fixture'),(702,'guest@migration.test','fixture')`)
	exec(`INSERT INTO device_pool(device_id,device_key,status) VALUES ('MIGRATE-SHARE','fixture',1)`)
	exec(`INSERT INTO device_bind(id,device_id,user_id,last_user_id) VALUES (801,'MIGRATE-SHARE',701,701)`)
	exec(`INSERT INTO device_shares(id,token_digest,binding_id,binding_revision,device_id,owner_id,expires_at,claimed_by)
		SELECT 901,UNHEX(REPEAT('1a',32)),id,binding_revision,device_id,user_id,UNIX_TIMESTAMP()+60,702
		FROM device_bind WHERE id=801`)
	exec(`INSERT INTO voip_device_auth(device_id,wx_app_id,wx_open_id,share_id,share_recipient,auth_status,invalid_at) VALUES
		('MIGRATE-SHARE','fixture','active',901,702,'active',NULL),
		('MIGRATE-SHARE','fixture','invalid',901,702,'invalid',CURRENT_TIMESTAMP-INTERVAL 4 MINUTE)`)
	exec(`INSERT INTO voip_shared_rooms(wx_app_id,room_id,device_id,wx_open_id,share_id,created_at,next_cancel_at,cancel_pending_since,ended_at) VALUES
		('fixture','active','MIGRATE-SHARE','active',901,CURRENT_TIMESTAMP-INTERVAL 8 MINUTE,NOW(),NULL,NULL),
		('fixture','missing','MIGRATE-SHARE','missing',902,CURRENT_TIMESTAMP-INTERVAL 8 MINUTE,NOW(),NULL,NULL),
		('fixture','invalid','MIGRATE-SHARE','invalid',901,CURRENT_TIMESTAMP-INTERVAL 8 MINUTE,NOW(),NULL,NULL),
		('fixture','pending','MIGRATE-SHARE','missing',902,CURRENT_TIMESTAMP-INTERVAL 8 MINUTE,NOW(),CURRENT_TIMESTAMP-INTERVAL 7 MINUTE,NULL),
		('fixture','ended','MIGRATE-SHARE','missing',902,CURRENT_TIMESTAMP-INTERVAL 8 MINUTE,NOW(),NULL,NOW())`)
	for i := 0; i < 2; i++ {
		if err := migrate.Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	for room, expectedAge := range map[string]int{"active": -1, "missing": 0, "invalid": 240, "pending": 420, "ended": -1} {
		var age int
		if err := db.Get(&age, `SELECT COALESCE(TIMESTAMPDIFF(SECOND,cancel_pending_since,CURRENT_TIMESTAMP(6)),-1)
			FROM voip_shared_rooms WHERE wx_app_id='fixture' AND room_id=?`, room); err != nil {
			t.Fatal(err)
		}
		if age < expectedAge || expectedAge == -1 && age != -1 || expectedAge >= 0 && age > expectedAge+10 {
			t.Errorf("room %s: pending age %d, want %d", room, age, expectedAge)
		}
	}
}

func resetTestSchema(t *testing.T, sqlDB *sqlx.DB) {
	t.Helper()
	ctx := context.Background()
	conn, err := sqlDB.Connx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	var databaseName string
	if err := conn.GetContext(ctx, &databaseName, `SELECT DATABASE()`); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(strings.ToLower(databaseName), "_test") {
		t.Fatalf("refusing to reset non-test database %q", databaseName)
	}
	var tables []string
	if err := conn.SelectContext(ctx, &tables, `SELECT table_name FROM information_schema.tables
		WHERE table_schema=DATABASE() AND table_type='BASE TABLE' ORDER BY table_name`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `SET FOREIGN_KEY_CHECKS=0`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := conn.ExecContext(context.Background(), `SET FOREIGN_KEY_CHECKS=1`); err != nil {
			t.Errorf("restore foreign key checks: %v", err)
		}
	}()
	for _, table := range tables {
		quoted := "`" + strings.ReplaceAll(table, "`", "``") + "`"
		if _, err := conn.ExecContext(ctx, `DROP TABLE IF EXISTS `+quoted); err != nil {
			t.Fatalf("drop test table %s: %v", quoted, err)
		}
	}
}

func TestQueueObservationUpgradePreservesRowsAndActiveLeases(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	resetTestSchema(t, db)
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, table := range []string{"recognition_outbox", "voip_remark_outbox", "ai_cloud_role_target"} {
			if _, err := db.Exec(`DELETE FROM ` + table + ` WHERE device_id IN ('upgrade','leased')`); err != nil {
				t.Error(err)
			}
		}
	}()
	// Reconstruct the immediately preceding schema only inside the guarded
	// disposable test database, including legacy UTC+8 first attempts.
	for _, table := range []string{"recognition_outbox", "voip_remark_outbox", "ai_cloud_role_target"} {
		if _, err := db.Exec(`ALTER TABLE ` + table + ` DROP COLUMN pending_since`); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`DROP TABLE admin_reset_mail_outbox`,
		`DELETE FROM schema_migrations WHERE component='core' AND version>=13`,
		`INSERT INTO recognition_outbox(device_id,bind_id,payload,attempts,next_at) VALUES('upgrade','1:1','{}',0,DATE_ADD(UTC_TIMESTAMP(6),INTERVAL 8 HOUR)),('leased','1:1','{}',1,DATE_ADD(UTC_TIMESTAMP(6),INTERVAL 1 HOUR))`,
		`INSERT INTO voip_remark_outbox(device_id,peer_id) VALUES('upgrade','peer')`,
		`INSERT INTO ai_cloud_role_target(device_id,user_id,binding_revision,role_id) VALUES('upgrade',1,1,'role')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"recognition_outbox", "voip_remark_outbox", "ai_cloud_role_target"} {
		var count int
		if err := db.Get(&count, `SELECT COUNT(*) FROM `+table+` WHERE device_id='upgrade' AND pending_since IS NOT NULL`); err != nil || count != 1 {
			t.Fatalf("%s lost existing data: count=%d err=%v", table, count, err)
		}
	}
	var due, held int
	if err := db.Get(&due, `SELECT COUNT(*) FROM recognition_outbox WHERE device_id='upgrade' AND next_at<=UTC_TIMESTAMP(6)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Get(&held, `SELECT COUNT(*) FROM recognition_outbox WHERE device_id='leased' AND attempts=1 AND next_at>UTC_TIMESTAMP(6)`); err != nil {
		t.Fatal(err)
	}
	if due != 1 || held != 1 {
		t.Fatalf("legacy due=%d active lease=%d", due, held)
	}
}

func TestOTAFamilyUpgradeFromCore23(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	resetTestSchema(t, db)
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("ALTER TABLE ota_firmware_releases DROP INDEX uq_ota_release_target_ver, DROP COLUMN build_number, DROP COLUMN firmware_family, ADD UNIQUE KEY uq_ota_release_target_ver (board_model,chip_model,hw_rev,version)")
	exec("ALTER TABLE device_ota_state DROP COLUMN current_build_number, DROP COLUMN target_build_number, DROP COLUMN firmware_family")
	const forget = "DELETE FROM schema_migrations WHERE component='core' AND version >= 24"
	exec(forget)
	const columns = "id,board_model,chip_model,version,download_url,file_size,sha256,changelog,allowlist_device_ids"
	const values = "?, 'board','chip','1.2.0','https://example.test/a',3,REPEAT('a',64),'',JSON_ARRAY()"
	exec("INSERT INTO ota_firmware_releases ("+columns+") VALUES ("+values+")", "legacy")
	exec("INSERT INTO device_ota_state(device_id,current_version,progress) VALUES('device','1.0.0',42)")
	for i := 0; i < 2; i++ {
		if err := migrate.Migrate(db); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			exec(forget)
		} // Simulate a restart after DDL, before the ledger write.
	}
	for _, q := range []string{"SELECT COUNT(*) FROM ota_firmware_releases WHERE id='legacy' AND version='1.2.0' AND build_number=1 AND firmware_family=''", "SELECT COUNT(*) FROM device_ota_state WHERE device_id='device' AND current_version='1.0.0' AND progress=42 AND firmware_family=''"} {
		var n int
		if err := db.Get(&n, q); err != nil || n != 1 {
			t.Fatal(q, n, err)
		}
	}
	const named = "INSERT INTO ota_firmware_releases (" + columns + ",firmware_family) VALUES (" + values + ",'team/repo')"
	exec(named, "named")
	exec("INSERT INTO ota_firmware_releases ("+columns+",firmware_family,build_number) VALUES ("+values+",'team/repo',112)", "second-build")
	exec("DELETE FROM schema_migrations WHERE component='core' AND version>=25")
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	var build uint32
	if err := db.Get(&build, "SELECT build_number FROM ota_firmware_releases WHERE id='second-build'"); err != nil || build != 112 {
		t.Fatal(build, err)
	}
	_, err := db.Exec(named, "duplicate")
	var duplicate *mysql.MySQLError
	if !errors.As(err, &duplicate) || duplicate.Number != 1062 {
		t.Fatalf("expected same-family unique conflict: %v", err)
	}
}

func TestCore38BackfillAudioASRTaskOwnerOnlyReplay(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	resetTestSchema(t, db)
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Seed mixed tasks: legacy audio_asr_llm without owner_only, audio_asr_llm with owner_only=false,
	// audio_asr_llm with non-object schemes[0], and image_batch_llm with owner_only=false (must stay false).
	insertTask := func(pubID, reqID, pipeline, snap string) {
		exec(`INSERT INTO recognition_task(public_id,device_id,user_id,request_id,bind_id,pipeline,primary_scheme_id,media_type,media_count,file_bytes,fingerprint,config_revision,month,units,status,snapshot,created_at)
			VALUES(?,'dev-b38',1,?,'bind-1',?,'sc1','audio',1,10,REPEAT('a',64),1,'2026-12',1,'succeeded',?,UTC_TIMESTAMP(6))`, pubID, reqID, pipeline, snap)
	}
	insertTask("pub-asr-missing", "req-asr-missing", "audio_asr_llm", `{"schemes":[{"scheme_id":"s1"}]}`)
	insertTask("pub-asr-false", "req-asr-false", "audio_asr_llm", `{"schemes":[{"scheme_id":"s1","owner_only":false}]}`)
	insertTask("pub-asr-scalar", "req-asr-scalar", "audio_asr_llm", `{"schemes":["bad-scalar"]}`)
	insertTask("pub-img-false", "req-img-false", "image_batch_llm", `{"schemes":[{"scheme_id":"image-scene","owner_only":false}]}`)

	// Replay core 38 twice to verify PK-cursor backfill + idempotency on real MySQL 8.
	for i := 0; i < 2; i++ {
		exec(`DELETE FROM schema_migrations WHERE component='core' AND version>=38`)
		if err := migrate.Migrate(db); err != nil {
			t.Fatalf("replay %d: %v", i+1, err)
		}
	}

	checkOwnerOnly := func(pubID, want string) {
		t.Helper()
		var got string
		if err := db.Get(&got, `SELECT COALESCE(JSON_UNQUOTE(JSON_EXTRACT(snapshot, '$.schemes[0].owner_only')), '<nil>') FROM recognition_task WHERE public_id=?`, pubID); err != nil {
			t.Fatalf("%s: %v", pubID, err)
		}
		if got != want {
			t.Fatalf("%s owner_only=%q want=%q", pubID, got, want)
		}
	}
	checkOwnerOnly("pub-asr-missing", "true")
	checkOwnerOnly("pub-asr-false", "true")
	checkOwnerOnly("pub-asr-scalar", "<nil>")
	checkOwnerOnly("pub-img-false", "false")
}

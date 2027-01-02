package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	adminapp "thing-connect/internal/admin"
	"thing-connect/internal/cleanup"
	"thing-connect/internal/model"
	"thing-connect/internal/service"
	"thing-connect/internal/store"
	mysqlstore "thing-connect/internal/store/mysql"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/userclient"
	usrhandler "thing-connect/user-server/handler"
)

type unbindPublisher struct {
	service.MQTTPublisher
	publish func(context.Context, string, byte, any) error
}

func (m unbindPublisher) PublishContext(ctx context.Context, topic string, qos byte, data any) error {
	return m.publish(ctx, topic, qos, data)
}

func TestForceUnbindCommitsCanonicalMutationAndAudit(t *testing.T) {
	for _, tc := range []struct {
		name        string
		targets     []string
		failPublish bool
	}{
		{"core", []string{}, false},
		{"full", []string{"ai", "voip", "call"}, false},
		{"partial_publish_failure", []string{"voip"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) { testForceUnbind(t, tc.targets, tc.failPublish) })
	}
}

func testForceUnbind(t *testing.T, want []string, failPublish bool) {
	cfg := loadConfig(t)
	sqlDB := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := mysqlmigrate.MigrateAdmin(sqlDB); err != nil {
		t.Fatalf("MigrateAdmin: %v", err)
	}

	ctx := context.Background()
	deviceID := fmt.Sprintf("admin-unbind-%d", time.Now().UnixNano())
	email := fmt.Sprintf("admin-unbind-%d@example.com", time.Now().UnixNano())
	userResult, err := sqlDB.ExecContext(ctx, `INSERT INTO users (email,password,bind_quota) VALUES (?, 'unused', 1)`, email)
	if err != nil {
		t.Fatal(err)
	}
	userID, _ := userResult.LastInsertId()
	t.Cleanup(func() {
		_, _ = sqlDB.Exec(`DELETE FROM admin_audit_log WHERE resource_type='device' AND resource_id=?`, deviceID)
		_, _ = sqlDB.Exec(`DELETE FROM cleanup_outbox WHERE device_id=?`, deviceID)
		_, _ = sqlDB.Exec(`DELETE FROM device_bind_log WHERE device_id=?`, deviceID)
		_, _ = sqlDB.Exec(`DELETE FROM device_bind WHERE device_id=?`, deviceID)
		_, _ = sqlDB.Exec(`DELETE FROM device_pool WHERE device_id=?`, deviceID)
		_, _ = sqlDB.Exec(`DELETE FROM users WHERE id=?`, userID)
	})
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO device_pool (device_id,device_key,status) VALUES (?,'key',1)`, deviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO device_bind (device_id,mac,assign,device_name,user_id,last_user_id,bind_time) VALUES (?,'AA:BB','dynamic','客厅',?,?,NOW())`, deviceID, userID, userID); err != nil {
		t.Fatal(err)
	}

	guestResult := sqlDB.MustExec(`INSERT INTO users(email,password) VALUES (?, "unused")`, "guest-"+email)
	guestID, _ := guestResult.LastInsertId()
	t.Cleanup(func() {
		_, _ = sqlDB.Exec("DELETE FROM device_shares WHERE device_id=?", deviceID)
		_, _ = sqlDB.Exec("DELETE FROM users WHERE id=?", guestID)
	})
	sqlDB.MustExec(`INSERT INTO device_shares(token_digest,binding_id,binding_revision,device_id,owner_id,expires_at,claimed_by) SELECT RANDOM_BYTES(32),id,binding_revision,device_id,user_id,UNIX_TIMESTAMP()+60,? FROM device_bind WHERE device_id=?`, guestID, deviceID)

	// No dispatcher runs in this fixture, so every inserted outbox row is observable.
	var calls atomic.Int32
	mqtt := unbindPublisher{publish: func(ctx context.Context, topic string, qos byte, data any) error {
		calls.Add(1)
		body, _ := json.Marshal(data)
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 3*time.Second || topic != "device/sn_"+deviceID+"/cmd" || qos != 1 || string(body) != `{"type":"unbind"}` {
			t.Errorf("notification topic=%q qos=%d body=%s deadline=%s", topic, qos, body, deadline)
		}
		var owner int64
		if err := sqlDB.GetContext(ctx, &owner, "SELECT user_id FROM device_bind WHERE device_id=?", deviceID); err != nil || owner != 0 {
			t.Errorf("published before commit: owner=%d err=%v", owner, err)
		}
		if failPublish {
			return errors.New("broker unavailable")
		}
		return nil
	}}
	bindings := mysqlstore.NewBindStore(sqlDB)
	bind := service.NewBindService(bindings, nil, mqtt, struct{ service.BindAttempts }{}, service.DefaultServiceConfig(), testenv.DiscardWatchRevokes{})
	var configured []cleanup.Target
	for _, name := range []string{"ai", "voip", "call"} {
		target := cleanup.Target{Name: name}
		if slices.Contains(want, name) {
			target.URL = "http://" + name + "-server"
		}
		configured = append(configured, target)
	}
	router := gin.New()
	usrhandler.RegisterForceUnbind(router, cfg.Internal.Key, bind, cleanup.TargetNames(configured))
	server := httptest.NewServer(router)
	defer server.Close()
	client, err := userclient.NewUnbinder(server.URL, cfg.Internal.Key)
	if err != nil {
		t.Fatal(err)
	}
	svc := adminapp.NewDeviceService(client, adminapp.NewStore(sqlDB))
	input := adminapp.ForceUnbindInput{DeviceID: deviceID, ExpectedUserID: userID, Actor: adminapp.AccessIdentity{UserID: 1}, Reason: "integration test", RequestID: "admin-unbind-test", Method: "POST", Path: "/test"}
	stale := input
	stale.ExpectedUserID = guestID
	if _, err := svc.ForceUnbind(ctx, stale); !errors.Is(err, adminapp.ErrConflict) {
		t.Fatalf("stale owner: %v", err)
	}
	missing := input
	missing.DeviceID += "-missing"
	if _, err := svc.ForceUnbind(ctx, missing); !errors.Is(err, adminapp.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}

	// Two racing requests must produce one mutation, one notification and one audit.
	type reply struct {
		result adminapp.ForceUnbindResult
		err    error
	}
	results := make(chan reply, 2)
	for i := 0; i < 2; i++ {
		go func() {
			result, err := svc.ForceUnbind(ctx, input)
			results <- reply{result, err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || !errors.Is(second.err, adminapp.ErrConflict) || first.result.CleanupTargets == nil || !slices.Equal(first.result.CleanupTargets, want) {
		t.Fatalf("unbind results: %+v %+v", first, second)
	}
	if _, err := svc.ForceUnbind(ctx, input); !errors.Is(err, adminapp.ErrConflict) {
		t.Fatalf("already unbound: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("publish calls=%d", calls.Load())
	}

	var state struct {
		Revision   int64  `db:"binding_revision"`
		Shares     int    `db:"shares"`
		UserID     int64  `db:"user_id"`
		DeviceName string `db:"device_name"`
		PoolStatus int    `db:"pool_status"`
		Quota      int    `db:"quota"`
	}
	if err := sqlDB.GetContext(ctx, &state, `SELECT b.binding_revision,(SELECT COUNT(*) FROM device_shares WHERE device_id=b.device_id) shares,b.user_id,b.device_name,p.status pool_status,u.bind_quota quota FROM device_bind b JOIN device_pool p ON p.device_id=b.device_id JOIN users u ON u.id=? WHERE b.device_id=?`, userID, deviceID); err != nil {
		t.Fatal(err)
	}
	if state.Revision != 2 || state.Shares != 0 || state.UserID != 0 || state.DeviceName != "" || state.PoolStatus != 0 || state.Quota != 2 {
		t.Fatalf("unexpected unbind state: %+v", state)
	}
	var targets []string
	if err := sqlDB.SelectContext(ctx, &targets, `SELECT target FROM cleanup_outbox WHERE device_id=? ORDER BY id`, deviceID); err != nil || !slices.Equal(targets, want) {
		t.Fatalf("cleanup=%v want=%v err=%v", targets, want, err)
	}
	for _, query := range []string{
		`SELECT COUNT(*) FROM admin_audit_log WHERE action='device.unbind' AND success=1 AND resource_id=?`,
		`SELECT COUNT(*) FROM device_bind_log WHERE action=2 AND device_id=?`,
	} {
		var count int
		if err := sqlDB.GetContext(ctx, &count, query, deviceID); err != nil || count != 1 {
			t.Fatalf("%s: count=%d err=%v", query, count, err)
		}
	}
	err = bindings.CommitClaim(ctx, deviceID, model.Fingerprint{MAC: "AA:BB"}, guestID)
	if len(want) == 0 {
		if err != nil {
			t.Fatalf("immediate core reclaim: %v", err)
		}
		if _, err := svc.ForceUnbind(ctx, input); !errors.Is(err, adminapp.ErrConflict) {
			t.Fatalf("late unbind after reclaim: %v", err)
		}
	} else if !errors.Is(err, store.ErrCleanupPending) {
		t.Fatalf("reclaimed before cleanup: %v", err)
	}
}

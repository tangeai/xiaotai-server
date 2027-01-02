package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"thing-connect/internal/admin"
	"thing-connect/internal/bindlimit"
	"thing-connect/internal/cache"
	"thing-connect/internal/config"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/devicewatch"
	"thing-connect/internal/model"
	"thing-connect/internal/mqttc"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/service"
	mysqlstore "thing-connect/internal/store/mysql"
	adminmysql "thing-connect/internal/store/mysql/admin"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestWatchRevokeIntegration(t *testing.T) {
	endpoint := os.Getenv("THING_CONNECT_VOIP_TEST_MQTT")
	if endpoint == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("missing test broker")
		}
		t.Skip("set THING_CONNECT_VOIP_TEST_MQTT for real MQTT")
	}
	cfg := loadConfig(t)
	db := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { db.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(migrate.MigrateAdmin(db))
	r := testenv.WatchRevokeRedis(t, cfg)
	ctx := context.Background()
	q := cache.NewWatchRevokeQueue(r)
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	broker, err := mqttc.New(config.MQTTCfg{Broker: endpoint, ClientID: "watch-server-" + run}, r)
	must(err)
	t.Cleanup(broker.Close)
	user := func(label string) int64 {
		result := db.MustExec("INSERT INTO users(email,password,bind_quota) VALUES (?,'fixture',10)", label+run+"@fixture.test")
		id, _ := result.LastInsertId()
		t.Cleanup(func() {
			db.MustExec("DELETE FROM admin_audit_log WHERE resource_type='user' AND resource_id=? AND request_id=?", id, run)
			db.MustExec("DELETE FROM users WHERE id=?", id)
			r.Del(ctx, fmt.Sprintf("thingconnect:user:disabled:%d", id), fmt.Sprintf("thingconnect:user:revoked_after:%d", id))
		})
		return id
	}
	owner, guest := user("owner"), user("guest")
	device := func(label string, user int64) string {
		id := label + run
		db.MustExec("INSERT INTO device_pool(device_id,device_key,status) VALUES (?,'fixture',1)", id)
		db.MustExec("INSERT INTO device_bind(device_id,user_id,last_user_id,device_name,bind_time) VALUES (?,?,?,'fixture',NOW())", id, user, user)
		t.Cleanup(func() {
			for _, table := range []string{"device_shares", "device_bind_log", "device_bind", "device_pool"} {
				db.MustExec("DELETE FROM "+table+" WHERE device_id=?", id)
			}
			r.Del(ctx, "watch_revoke:bound:"+id, "report_fp:"+id, "pending_bind:"+id, "online:mac_"+id)
		})
		return id
	}
	stream, own, reset, force := device("stream", owner), device("own", guest), device("reset", owner), device("force", owner)
	policy, err := cfg.BindAttempt.Policy()
	must(err)
	limiter, err := bindlimit.New(&cache.BindAttemptStore{Client: r}, policy)
	must(err)
	var dispatcher *devicewatch.RevokeDispatcher
	var sharing *deviceshare.Service
	var bind *service.BindService
	var stop func()
	start := func() {
		dispatcher = devicewatch.NewRevokeDispatcher(cache.NewWatchRevokeQueue(r), broker)
		sharing, err = deviceshare.New(mysqlstore.NewDeviceShares(db), redisview.DeviceList{Client: r}, deviceshare.Policy{InviteTTLMinutes: 15}, dispatcher)
		must(err)
		bind = service.NewBindService(mysqlstore.NewBindStore(db), mysqlstore.NewCacheStore(r), broker, limiter, service.DefaultServiceConfig(), dispatcher)
		worker, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); dispatcher.Run(worker) }()
		stop = func() { cancel(); <-done }
		t.Cleanup(stop)
	}
	wait := func(check func() bool) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for !check() {
			if time.Now().After(deadline) {
				t.Fatal("queue condition timed out")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	grant := func(device string, from, to int64) int64 {
		t.Helper()
		invite, err := sharing.CreateInvite(ctx, from, device)
		must(err)
		id, err := sharing.ClaimInvite(ctx, to, invite.Token)
		must(err)
		return id
	}
	messages := make(chan mqtt.Message, 32)
	subscribe := func(id string) mqtt.Client {
		t.Helper()
		client := mqtt.NewClient(mqtt.NewClientOptions().AddBroker(endpoint).SetClientID("sn_" + id).SetCleanSession(true).SetAutoReconnect(false))
		for _, operation := range []func() mqtt.Token{client.Connect, func() mqtt.Token {
			return client.Subscribe("device/sn_"+id+"/cmd", 1, func(_ mqtt.Client, m mqtt.Message) { messages <- m })
		}} {
			tok := operation()
			if !tok.WaitTimeout(3 * time.Second) {
				t.Fatal("connect or SUBACK timed out")
			}
			must(tok.Error())
		}
		t.Cleanup(func() { client.Disconnect(250) })
		return client
	}
	receive := func() mqtt.Message {
		t.Helper()
		select {
		case m := <-messages:
			if m.Qos() != 1 || m.Retained() {
				t.Fatal("unexpected MQTT flags")
			}
			return m
		case <-time.After(15 * time.Second):
			t.Fatal("device command timed out")
			return nil
		}
	}
	var delivered int64
	confirm := func(client mqtt.Client, id, reason string, since int64, m mqtt.Message) int64 {
		t.Helper()
		var cmd struct {
			Type    string
			Payload struct {
				Reason    string
				RevokedAt int64 `json:"revoked_at"`
			}
		}
		must(json.Unmarshal(m.Payload(), &cmd))
		if m.Topic() != "device/sn_"+id+"/cmd" || cmd.Type != "watch_revoke" || cmd.Payload.Reason != reason || cmd.Payload.RevokedAt < since || cmd.Payload.RevokedAt > time.Now().Unix() {
			t.Fatalf("wrong command: %s", m.Payload())
		}
		tok := client.Publish("device/sn_"+id+"/ack", 1, false, `{"ack":true}`)
		if !tok.WaitTimeout(2 * time.Second) {
			t.Fatal("ACK publish timed out")
		}
		must(tok.Error())
		delivered++
		wait(func() bool {
			return r.HGet(ctx, "watch_revoke:stats", "delivered_total").Val() == strconv.FormatInt(delivered, 10)
		})
		return cmd.Payload.RevokedAt
	}
	start()
	invite, err := sharing.CreateInvite(ctx, owner, stream)
	must(err)
	must(sharing.CancelInvite(ctx, owner, invite.ID))
	if r.Exists(ctx, "watch_revoke:stats").Val() != 0 {
		t.Fatal("unclaimed invitation enqueued")
	}
	live := subscribe(stream)
	id := grant(stream, owner, guest)
	triggered := time.Now()
	must(sharing.LeaveShare(ctx, guest, id))
	confirm(live, stream, "share_left", triggered.Unix(), receive())
	t.Logf("online leave through ACK and queue completion: %v", time.Since(triggered))
	live.Disconnect(250)
	id = grant(stream, owner, guest)
	triggered = time.Now()
	must(sharing.RevokeShare(ctx, owner, id))
	watch := mysqlstore.NewDeviceWatch(db)
	if _, err := watch.Open(ctx, stream, guest); !errors.Is(err, devicewatch.ErrDenied) {
		t.Fatal("guest still authorized")
	}
	_, err = watch.Open(ctx, stream, owner)
	must(err)
	wait(func() bool { return dispatcher.Metrics()["watch_revoke_retry_total"] >= 1 })
	if dispatcher.Health(ctx) != nil || dispatcher.Metrics()["watch_revoke_publish_failed_total"] != 0 {
		t.Fatal("device timeout counted as outage")
	}
	stop()
	var pending devicewatch.PendingRevoke
	must(json.Unmarshal([]byte(r.HGet(ctx, "watch_revoke:items", stream).Val()), &pending))
	if pending.Attempts != 1 || pending.RevokedAt < triggered.Unix() {
		t.Fatal("PUBACK removed pending event")
	}
	live = subscribe(stream)
	suback := time.Now()
	start()
	stamp := confirm(live, stream, "share_revoked", triggered.Unix(), receive())
	elapsed := time.Since(suback)
	if stamp != pending.RevokedAt || elapsed > 15*time.Second || r.HExists(ctx, "watch_revoke:items", stream).Val() {
		t.Fatal("restart did not redeliver the same event within budget")
	}
	var evidence struct {
		devicewatch.RevokeEvent
		Attempts  int
		First     int64 `json:"first_enqueued_ms"`
		Delivered int64 `json:"delivered_ms"`
	}
	records, err := r.ZRange(ctx, "watch_revoke:delivered", -1, -1).Result()
	must(err)
	if len(records) != 1 {
		t.Fatal("missing delivery evidence")
	}
	must(json.Unmarshal([]byte(records[0]), &evidence))
	if evidence.DeviceID != stream || evidence.Reason != "share_revoked" || evidence.RevokedAt != stamp || evidence.Attempts < 2 || evidence.First != pending.FirstEnqueuedMS || evidence.Delivered < suback.UnixMilli() {
		t.Fatal("invalid replay evidence")
	}
	t.Logf("clean-session SUBACK through ACK after dispatcher restart: %v, attempts=%d", elapsed, evidence.Attempts)
	ordinary := subscribe(reset)
	triggered = time.Now()
	must(bind.ResetWithCleanup(ctx, reset, owner, nil))
	if string(receive().Payload()) != `{"type":"unbind"}` {
		t.Fatal("legacy unbind must arrive first")
	}
	confirm(ordinary, reset, "unbound", triggered.Unix(), receive())

	// Rebind during the forced unbind ACK wait. The old timeout must not
	// recreate the canceled event, even after the next retry would be due.
	forced := subscribe(force)
	triggered = time.Now()
	must(bind.ForceResetWithCleanup(ctx, force, owner, nil))
	if string(receive().Payload()) != `{"type":"unbind"}` {
		t.Fatal("force unbind order")
	}
	old := receive()
	var cmd struct {
		Type    string
		Payload struct {
			Reason    string
			RevokedAt int64 `json:"revoked_at"`
		}
	}
	must(json.Unmarshal(old.Payload(), &cmd))
	if old.Topic() != "device/sn_"+force+"/cmd" || cmd.Type != "watch_revoke" || cmd.Payload.Reason != "unbound" || cmd.Payload.RevokedAt < triggered.Unix() || cmd.Payload.RevokedAt > time.Now().Unix() || !r.HExists(ctx, "watch_revoke:leases", force).Val() {
		t.Fatal("missing in-flight unbound")
	}
	for _, key := range []string{"pending_bind:" + force, "report_fp:" + force, "online:mac_" + force} {
		must(r.Set(ctx, key, "mac_"+force, time.Minute).Err())
	}
	rebind := service.NewBindService(mysqlstore.NewBindStore(db), mysqlstore.NewCacheStore(r), nil, limiter, service.DefaultServiceConfig(), dispatcher)
	must(rebind.BindByDeviceID(ctx, owner, force, model.Fingerprint{}))
	select {
	case <-messages:
		t.Fatal("stale unbound after rebind")
	case <-time.After(5500 * time.Millisecond):
	}
	if r.HExists(ctx, "watch_revoke:items", force).Val() {
		t.Fatal("canceled item resurrected")
	}
	forced.Disconnect(250)

	// Disable an owner who also holds a grant. The owned device appears in
	// both the binding and grant queries, but must be enqueued only once.
	ownClient := subscribe(own)
	grant(own, guest, owner)
	grant(stream, owner, guest)
	statuses := admin.NewUserStatusService(adminmysql.UserStatusStore{DB: db}, cache.UserRevocations{Client: r}, q)
	if err := statuses.Update(ctx, guest, 0, 0, admin.AuditEvent{}); !errors.Is(err, admin.ErrConflict) {
		t.Fatal("stale update accepted", err)
	}
	if n := r.HGet(ctx, "watch_revoke:stats", "enqueued_total").Val(); n != "4" {
		t.Fatal("rolled back status change triggered queue", n)
	}
	triggered = time.Now()
	must(statuses.Update(ctx, guest, 1, 0, admin.AuditEvent{AdminUserID: 1, RequestID: run, Reason: "test", Success: true}))
	clients := map[string]mqtt.Client{own: ownClient, stream: live}
	for len(clients) > 0 {
		m := receive()
		var found string
		for id, c := range clients {
			if m.Topic() == "device/sn_"+id+"/cmd" {
				confirm(c, id, "account_disabled", triggered.Unix(), m)
				found = id
				break
			}
		}
		if found == "" {
			t.Fatal("duplicate or unrelated disabled device")
		}
		delete(clients, found)
	}
	stop()
	start()
	wait(func() bool { return dispatcher.Metrics()["watch_revoke_backlog_measured_at_ms"] > 0 })
	metrics := dispatcher.Metrics()
	if metrics["watch_revoke_pending"] != 0 || metrics["watch_revoke_enqueued_total"] != 6 || metrics["watch_revoke_delivered_total"] != 5 || dispatcher.Health(ctx) != nil {
		t.Fatal(metrics)
	}
	t.Logf("heartbeat evidence: %v", metrics)
}

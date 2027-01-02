// Integration tests for call-server (device-to-device calling). Runs against
// the same real MySQL + Redis as integration_test.go, reusing its helpers
// (loadConfig/doPost/parseResp/dataString) since this file is in the same
// package. MQTT is faked (fakeBroker) so tests don't need a live broker and
// can assert on exactly what was published.
package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"

	"thing-connect/call-server/apiresp"
	callhandler "thing-connect/call-server/handler"
	"thing-connect/internal/analytics"
	"thing-connect/internal/cache"
	callservice "thing-connect/internal/call"
	"thing-connect/internal/config"
	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/mqttc"
	"thing-connect/internal/presence/redisview"
	mysqlstore "thing-connect/internal/store/mysql"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/voip"
)

// ── fake MQTT broker ─────────────────────────────────────────────────────────

type publishedMsg struct {
	ID    string
	Topic string
	QoS   byte
	Type  string
	From  string
	Msg   map[string]any
}

type fakeBroker struct {
	mu         sync.Mutex
	online     map[string]bool
	published  []publishedMsg
	publishErr error
	failedID   string
}

func newFakeBroker() *fakeBroker {
	return &fakeBroker{online: map[string]bool{}}
}

func (b *fakeBroker) SetOnline(deviceID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.online["sn_"+deviceID] = true
}

func (b *fakeBroker) IsOnline(_ context.Context, clientID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.online[clientID]
}

func (b *fakeBroker) PublishContext(_ context.Context, topic string, qos byte, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var env struct {
		ID   string         `json:"msg_id"`
		Type string         `json:"type"`
		From string         `json:"from"`
		Msg  map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.publishErr != nil {
		b.failedID = env.ID
		return b.publishErr
	}
	b.published = append(b.published, publishedMsg{ID: env.ID, Topic: topic, QoS: qos, Type: env.Type, From: env.From, Msg: env.Msg})
	return nil
}

// findPublished returns the most recent message of msgType sent on a topic
// containing clientIDSubstr (e.g. "sn_TIRZ...").
func (b *fakeBroker) findPublished(msgType, clientIDSubstr string) *publishedMsg {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := len(b.published) - 1; i >= 0; i-- {
		m := b.published[i]
		if m.Type == msgType && strings.Contains(m.Topic, clientIDSubstr) {
			return &m
		}
	}
	return nil
}

// ── suite ────────────────────────────────────────────────────────────────────

type callBatch struct{ analytics.FlushBatch }

func (b *callBatch) ApplyBatch(_ context.Context, v analytics.FlushBatch) error {
	b.FlushBatch = v
	return nil
}

type callSuite struct {
	collector *analytics.Collector
	batch     *callBatch
	usage     *atomic.Int64
	calls     *callservice.Service
	callSrv   *httptest.Server
	sqlDB     *sqlx.DB
	rdb       *redis.Client
	cfg       *config.Config
	broker    *fakeBroker
	devices   []string
}

func newCallSuite(t *testing.T) *callSuite {
	t.Helper()
	return newCallSuiteWithRooms(t, func(r *cache.CallRooms) callservice.Rooms { return r })
}

func newCallSuiteWithRooms(t *testing.T, rooms func(*cache.CallRooms) callservice.Rooms) *callSuite {
	t.Helper()
	return newCallSuiteWithLookup(t, rooms, func(db *sqlx.DB) callhandler.CallProfileLookup { return mysqlstore.NewCallProfileStore(db) })
}

func newCallSuiteWithLookup(t *testing.T, rooms func(*cache.CallRooms) callservice.Rooms, lookup func(*sqlx.DB) callhandler.CallProfileLookup) *callSuite {
	t.Helper()
	gin.SetMode(gin.TestMode)

	cfg := loadConfig(t)
	sqlDB := testenv.OpenDBOrSkip(t, cfg)
	if err := mysqlmigrate.Migrate(sqlDB); err != nil {
		t.Fatalf("migrate.Migrate: %v", err)
	}
	rdb := testenv.OpenRedisOrSkip(t, cfg)

	broker := newFakeBroker()
	devStore := mysqlstore.NewDeviceStore(sqlDB)

	r := gin.New()
	profiles := lookup(sqlDB)
	callNotifier := mqttc.NewCallNotifier(broker)
	callNotifier.SetCallProfiles(profiles)
	calls := callservice.NewService(callPresenceOK, rooms(cache.NewCallRooms(rdb)), callNotifier)
	contactHTTP := callhandler.NewServer(cfg, sqlDB, calls, broker, devStore, mysqlstore.NewCallCleanupStore(sqlDB), mysqlstore.NewVoipAuthorizations(sqlDB))
	usage := new(atomic.Int64)
	batch := new(callBatch)
	collector := analytics.New("call-server", batch, cache.NewAnalyticsHLL(rdb))
	contactHTTP.RecordDeviceOnly = func(id string) { collector.RecordDeviceOnly(analytics.DeviceCall, id) }
	contactHTTP.RecordUsage = func(id, kind string) {
		if id == "" || (kind != "video" && kind != "audio") {
			t.Error("invalid call analytics")
		}
		collector.Record(analytics.DeviceCall, id, analytics.Dim{Key: "call_type", Val: kind})
		usage.Add(1)
	}
	contactHTTP.SetCallProfiles(profiles)
	contactHTTP.SetConnectionProofs(callservice.NewConnectionProofs(cache.NewCallRooms(rdb), deviceprofile.NewService(mysqlstore.NewDeviceProfileStore(sqlDB))))
	contactHTTP.SetContactNames(mysqlstore.NewContactNamesStore(sqlDB))
	contactHTTP.SetRemarks(voip.NewRemarks(mysqlstore.NewVoipRemarkStore(sqlDB), mqttc.NewRemarkNotifier(broker)))
	contactHTTP.Register(r)

	srv := httptest.NewServer(r)
	cs := &callSuite{collector: collector, batch: batch, usage: usage, calls: calls, callSrv: srv, sqlDB: sqlDB, rdb: rdb, cfg: cfg, broker: broker}
	t.Cleanup(func() {
		for _, deviceID := range cs.devices {
			_ = rdb.Del(context.Background(), "room:unbound-revision:"+deviceID, "room:lock:"+deviceID).Err()
			_, _ = sqlDB.Exec(`DELETE FROM call_contact WHERE device_id_a=? OR device_id_b=?`, deviceID, deviceID)
			_, _ = sqlDB.Exec(`DELETE FROM voip_device_auth WHERE device_id=?`, deviceID)
			_, _ = sqlDB.Exec(`DELETE FROM device_profile WHERE device_id=?`, deviceID)
			_, _ = sqlDB.Exec(`DELETE FROM device_bind WHERE device_id=?`, deviceID)
			_, _ = sqlDB.Exec(`DELETE FROM device_pool WHERE device_id=?`, deviceID)
		}
		srv.Close()
		rdb.Close()
		sqlDB.Close()
	})
	return cs
}

func (cs *callSuite) POST(t *testing.T, path, jwtTok string, body any) *apiResp {
	t.Helper()
	resp := doPost(t, cs.callSrv.URL+path, jwtTok, body)
	if path == "/v1/call/request" && resp.Code == 200 {
		id := dataString(t, resp, "room_id")
		t.Cleanup(func() {
			ctx := context.Background()
			cs.rdb.ZRem(ctx, "call:rooms:active", id)
			cs.rdb.Del(ctx, "room:"+id, "room:"+id+":answered", "room:"+id+":rejected_by")
		})
	}
	return resp
}

func (cs *callSuite) POSTInternal(t *testing.T, path string, body any) *apiResp {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, cs.callSrv.URL+path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Internal-Key", cs.cfg.Internal.Key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return parseResp(t, resp)
}

func (cs *callSuite) GET(t *testing.T, path, jwtTok string) *apiResp {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, cs.callSrv.URL+path, nil)
	if jwtTok != "" {
		req.Header.Set("Authorization", "Bearer "+jwtTok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return parseResp(t, resp)
}

func (cs *callSuite) PUT(t *testing.T, path, jwtTok string, body any) *apiResp {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPut, cs.callSrv.URL+path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	if jwtTok != "" {
		req.Header.Set("Authorization", "Bearer "+jwtTok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT %s: %v", path, err)
	}
	return parseResp(t, resp)
}

func (cs *callSuite) DELETE(t *testing.T, path, jwtTok string) *apiResp {
	t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, cs.callSrv.URL+path, nil)
	if jwtTok != "" {
		req.Header.Set("Authorization", "Bearer "+jwtTok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE %s: %v", path, err)
	}
	return parseResp(t, resp)
}

// deviceJWT mints a JWT with the device_id claim, matching what device-server's
// /v1/device/token issues (internal/service/device.go issueMQTTToken) — call-server
// validates it the same way voip-server does, so tests don't need a real device-server.
func deviceJWT(t *testing.T, secret, deviceID string) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"device_id": deviceID,
		"iat":       time.Now().Unix(),
		"exp":       time.Now().Add(time.Hour).Unix(),
	})
	signed, err := tok.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("deviceJWT: %v", err)
	}
	return signed
}

func userJWT(t *testing.T, secret string, userID int64) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": userID,
		"iat":     time.Now().Unix(),
		"exp":     time.Now().Add(time.Hour).Unix(),
	})
	signed, err := tok.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("userJWT: %v", err)
	}
	return signed
}

var deviceSeq int64

func uniqueDeviceID(t *testing.T) string {
	deviceSeq++
	return fmt.Sprintf("TESTDEV%d%d", time.Now().UnixNano(), deviceSeq)
}

func minTestStr(a, b string) string {
	if a < b {
		return a
	}
	return b
}

func maxTestStr(a, b string) string {
	if a > b {
		return a
	}
	return b
}

// seedDevice inserts device_pool + device_bind rows so GetDeviceKey/GetBindByDeviceID
// resolve, mirroring what a real bind flow would have produced.
func (cs *callSuite) seedDevice(t *testing.T, deviceID string, userID int64) {
	t.Helper()
	cs.devices = append(cs.devices, deviceID)
	if _, err := cs.sqlDB.Exec(
		`INSERT INTO device_pool (device_id, device_key, status) VALUES (?, ?, 1)
		 ON DUPLICATE KEY UPDATE device_key=device_key`,
		deviceID, "key-"+deviceID); err != nil {
		t.Fatalf("seedDevice pool: %v", err)
	}
	if _, err := cs.sqlDB.Exec(
		`INSERT INTO device_bind (device_id, user_id, assign) VALUES (?, ?, 'dynamic')
		 ON DUPLICATE KEY UPDATE user_id=?`,
		deviceID, userID, userID); err != nil {
		t.Fatalf("seedDevice bind: %v", err)
	}
}

// seedContact inserts an accepted (or given-status) call_contact row for (a,b).
func (cs *callSuite) seedContact(t *testing.T, a, b string, userA, userB int64, status int) {
	t.Helper()
	idA, idB, uA, uB := a, b, userA, userB
	if idA > idB {
		idA, idB, uA, uB = b, a, userB, userA
	}
	if _, err := cs.sqlDB.Exec(
		`INSERT INTO call_contact (device_id_a, device_id_b, source, initiator, user_id_a, user_id_b, status)
		 VALUES (?, ?, 'manual', 'a', ?, ?, ?)
		 ON DUPLICATE KEY UPDATE status=?`,
		idA, idB, uA, uB, status, status); err != nil {
		t.Fatalf("seedContact: %v", err)
	}
}

func (cs *callSuite) roomIDForLock(t *testing.T, deviceID string) string {
	t.Helper()
	v, err := cs.rdb.Get(context.Background(), "room:lock:"+deviceID).Result()
	if errors.Is(err, redis.Nil) {
		return ""
	}
	if err != nil {
		t.Fatalf("roomIDForLock: %v", err)
	}
	return v
}

// ── tests ────────────────────────────────────────────────────────────────────

func TestCall_SingleCallEndToEnd(t *testing.T) {
	cs := newCallSuite(t)
	a, b := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 1001)
	cs.seedDevice(t, b, 1002)
	cs.seedContact(t, a, b, 1001, 1002, 1)
	cs.broker.SetOnline(b)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)
	jwtB := deviceJWT(t, cs.cfg.JWTSecret, b)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b}, "call_type": "video"})
	if r.Code != 200 {
		t.Fatalf("call/request: want code=200, got %d msg=%s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")
	if roomID == "" {
		t.Fatal("call/request: empty room_id")
	}
	if msg := cs.broker.findPublished("call_incoming", "sn_"+b); msg == nil {
		t.Fatal("expected call_incoming published to b")
	}

	r2 := cs.POST(t, "/v1/call/device/info", jwtB, map[string]any{"device_id": a, "room_id": roomID, "purpose": "call"})
	if r2.Code != 200 {
		t.Fatalf("call/device/info: want code=200, got %d msg=%s", r2.Code, r2.Msg)
	}
	if dataString(t, r2, "token") == "" {
		t.Fatal("call/device/info: empty token")
	}
	if got := dataString(t, r2, "device_id"); got != a {
		t.Fatalf("call/device/info: device_id = %q, want %q", got, a)
	}
	if cs.roomIDForLock(t, a) != roomID || cs.roomIDForLock(t, b) != roomID {
		t.Fatal("expected both caller and answerer locked to room")
	}

	r3 := cs.POST(t, "/v1/call/hangup", jwtA, map[string]any{"room_id": roomID})
	if r3.Code != 200 {
		t.Fatalf("call/hangup: want code=200, got %d msg=%s", r3.Code, r3.Msg)
	}
	if cs.roomIDForLock(t, a) != "" || cs.roomIDForLock(t, b) != "" {
		t.Fatal("expected both locks released after leave")
	}
	if msg := cs.broker.findPublished("room_cancel", "sn_"+b); msg == nil || msg.Msg["reason"] != "hangup" {
		t.Fatalf("expected room_cancel{reason:hangup} to b, got %+v", msg)
	}
}

func TestCall_GroupCallOnlyOneAnswers(t *testing.T) {
	cs := newCallSuite(t)
	a, b1, b2 := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 2001)
	cs.seedDevice(t, b1, 2002)
	cs.seedDevice(t, b2, 2003)
	cs.seedContact(t, a, b1, 2001, 2002, 1)
	cs.seedContact(t, a, b2, 2001, 2003, 1)
	cs.broker.SetOnline(b1)
	cs.broker.SetOnline(b2)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)
	jwtB1 := deviceJWT(t, cs.cfg.JWTSecret, b1)
	jwtB2 := deviceJWT(t, cs.cfg.JWTSecret, b2)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b1, b2}, "call_type": "video"})
	if r.Code != 200 {
		t.Fatalf("call/request: %d %s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")

	r1 := cs.POST(t, "/v1/call/device/info", jwtB1, map[string]any{"device_id": a, "room_id": roomID, "purpose": "call"})
	if r1.Code != 200 {
		t.Fatalf("b1 answer: want 0, got %d %s", r1.Code, r1.Msg)
	}
	r2 := cs.POST(t, "/v1/call/device/info", jwtB2, map[string]any{"device_id": a, "room_id": roomID, "purpose": "call"})
	if r2.Code != 40210 {
		t.Fatalf("b2 answer: want 40210 already answered, got %d %s", r2.Code, r2.Msg)
	}
	retry := cs.POST(t, "/v1/call/device/info", jwtB1, map[string]any{"device_id": a, "room_id": roomID, "purpose": "call"})
	if retry.Code != 200 {
		t.Fatal(retry.Code)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cs.collector.Run(ctx)
	devices := map[string]uint64{}
	for _, row := range cs.batch.DeviceRows {
		devices[row.DeviceID] += row.Count
	}
	if len(cs.batch.Rows) != 2 || cs.batch.Rows[0].DimKey != "" || cs.batch.Rows[0].Count != 1 || cs.batch.Rows[1].DimVal != "video" || len(devices) != 2 || devices[a] != 1 || devices[b1] != 1 {
		t.Fatal(cs.batch)
	}
	t.Log("one call, two devices after winner retry and rejected peer")
	if msg := cs.broker.findPublished("room_cancel", "sn_"+b2); msg == nil || msg.Msg["reason"] != "accepted_by_other" {
		t.Fatalf("expected room_cancel{accepted_by_other} to b2, got %+v", msg)
	}
}

func TestCall_AllOffline(t *testing.T) {
	cs := newCallSuite(t)
	a, b := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 3001)
	cs.seedDevice(t, b, 3002)
	cs.seedContact(t, a, b, 3001, 3002, 1)
	// b left offline on purpose

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)
	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b}, "call_type": "video"})
	if cs.usage.Load() != 0 {
		t.Fatal("offline counted")
	}
	if r.Code != 40201 {
		t.Fatalf("want 40201 all offline, got %d %s", r.Code, r.Msg)
	}
	if cs.roomIDForLock(t, a) != "" {
		t.Fatal("expected no room lock created when all targets offline")
	}
}

func TestCall_OfflineTargetCountsAsRejected(t *testing.T) {
	cs := newCallSuite(t)
	a, b, c := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 4001)
	cs.seedDevice(t, b, 4002)
	cs.seedDevice(t, c, 4003)
	cs.seedContact(t, a, b, 4001, 4002, 1)
	cs.seedContact(t, a, c, 4001, 4003, 1)
	cs.broker.SetOnline(b)
	// c left offline — should be pre-counted as rejected

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)
	jwtB := deviceJWT(t, cs.cfg.JWTSecret, b)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b, c}, "call_type": "audio"})
	if r.Code != 200 {
		t.Fatalf("call/request: %d %s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")

	r2 := cs.POST(t, "/v1/call/reject", jwtB, map[string]any{"room_id": roomID, "reason": "busy"})
	if r2.Code != 200 {
		t.Fatalf("call/reject: %d %s", r2.Code, r2.Msg)
	}
	if msg := cs.broker.findPublished("room_cancel", "sn_"+a); msg == nil || msg.Msg["reason"] != "all_rejected" {
		t.Fatalf("expected room_cancel{all_rejected} to a (since c was pre-rejected offline), got %+v", msg)
	}
	if cs.roomIDForLock(t, a) != "" {
		t.Fatal("expected room fully released (caller lock gone) after all_rejected")
	}
}

func TestCall_DuplicateRequestReturnsBusyWithExistingRoom(t *testing.T) {
	cs := newCallSuite(t)
	a, b, c := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 5001)
	cs.seedDevice(t, b, 5002)
	cs.seedDevice(t, c, 5003)
	cs.seedContact(t, a, b, 5001, 5002, 1)
	cs.seedContact(t, a, c, 5001, 5003, 1)
	cs.broker.SetOnline(b)
	cs.broker.SetOnline(c)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)
	r1 := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b}, "call_type": "video"})
	if r1.Code != 200 {
		t.Fatalf("first request: %d %s", r1.Code, r1.Msg)
	}
	roomID := dataString(t, r1, "room_id")

	r2 := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{c}, "call_type": "video"})
	if cs.usage.Load() != 1 {
		t.Fatal("duplicate call counted")
	}
	if r2.Code != 40202 {
		t.Fatalf("second request: want 40202 busy, got %d %s", r2.Code, r2.Msg)
	}
	if got := dataString(t, r2, "room_id"); got != roomID {
		t.Fatalf("second request room_id = %q, want existing %q", got, roomID)
	}
}

func TestCall_AnsweringNewCallReleasesOldRoom(t *testing.T) {
	cs := newCallSuite(t)
	a, b, c := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 6001)
	cs.seedDevice(t, b, 6002)
	cs.seedDevice(t, c, 6003)
	cs.seedContact(t, a, b, 6001, 6002, 1)
	cs.seedContact(t, a, c, 6001, 6003, 1)
	cs.broker.SetOnline(a)
	cs.broker.SetOnline(b)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)
	jwtB := deviceJWT(t, cs.cfg.JWTSecret, b)
	jwtC := deviceJWT(t, cs.cfg.JWTSecret, c)

	// A calls B, B answers -> room1 (A=caller, B=answered_by)
	r1 := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b}, "call_type": "video"})
	room1 := dataString(t, r1, "room_id")
	ans := cs.POST(t, "/v1/call/device/info", jwtB, map[string]any{"device_id": a, "room_id": room1, "purpose": "call"})
	if ans.Code != 200 {
		t.Fatalf("b answers room1: %d %s", ans.Code, ans.Msg)
	}

	// C calls A -> room2 (A is a target)
	r2 := cs.POST(t, "/v1/call/request", jwtC, map[string]any{"targets": []string{a}, "call_type": "video"})
	if r2.Code != 200 {
		t.Fatalf("c calls a: %d %s", r2.Code, r2.Msg)
	}
	room2 := dataString(t, r2, "room_id")

	// A answers C's call while still locked to room1 -> room1 must auto-release.
	ans2 := cs.POST(t, "/v1/call/device/info", jwtA, map[string]any{"device_id": c, "room_id": room2, "purpose": "call"})
	if ans2.Code != 200 {
		t.Fatalf("a answers room2: %d %s", ans2.Code, ans2.Msg)
	}

	if msg := cs.broker.findPublished("room_cancel", "sn_"+b); msg == nil || msg.Msg["reason"] != "caller_left" {
		t.Fatalf("expected room_cancel{caller_left} to b, got %+v", msg)
	}
	if cs.roomIDForLock(t, b) != "" {
		t.Fatal("expected b's lock released when room1 auto-released")
	}
	if cs.roomIDForLock(t, a) != room2 {
		t.Fatalf("expected a locked to room2, got %q", cs.roomIDForLock(t, a))
	}
}

func TestContacts_RequestRespondAndList(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, d1, 7001)
	cs.seedDevice(t, d2, 7002)

	jwt1 := deviceJWT(t, cs.cfg.JWTSecret, d1)
	jwt2 := deviceJWT(t, cs.cfg.JWTSecret, d2)

	r := cs.POST(t, "/v1/call/device/contacts/request", jwt1, map[string]any{"target_device_id": d2})
	if r.Code != 200 {
		t.Fatalf("request: %d %s", r.Code, r.Msg)
	}
	if got := dataString(t, r, "status"); got != "pending" {
		t.Fatalf("request status = %q, want pending", got)
	}
	if msg := cs.broker.findPublished("callers_update", "sn_"+d2); msg == nil {
		t.Fatal("request target did not receive callers_update")
	} else if msg.Msg["action"] != "request" || msg.Msg["contact_type"] != "device" || msg.Msg["peer_id"] != d1 {
		t.Fatalf("request callers_update payload=%+v", msg.Msg)
	}
	pending := cs.GET(t, "/v1/call/device/contacts/pending", jwt2)
	if pending.Code != 200 {
		t.Fatalf("pending: %d %s", pending.Code, pending.Msg)
	}
	var pendingData struct {
		Pending []struct {
			PeerDeviceID string `json:"peer_device_id"`
			Type         string `json:"type"`
		} `json:"pending"`
	}
	if err := json.Unmarshal(pending.Data, &pendingData); err != nil || len(pendingData.Pending) != 1 || pendingData.Pending[0].PeerDeviceID != d1 || pendingData.Pending[0].Type != "device" {
		t.Fatalf("pending payload=%s err=%v", string(pending.Data), err)
	}

	r2 := cs.POST(t, "/v1/call/device/contacts/respond", jwt2, map[string]any{"peer_device_id": d1, "action": "accept"})
	if r2.Code != 200 {
		t.Fatalf("respond: %d %s", r2.Code, r2.Msg)
	}
	if msg := cs.broker.findPublished("callers_update", "sn_"+d1); msg == nil {
		t.Fatal("request initiator did not receive callers_update after response")
	} else if msg.Msg["action"] != "accept" || msg.Msg["contact_type"] != "device" || msg.Msg["peer_id"] != d2 {
		t.Fatalf("accept callers_update payload=%+v", msg.Msg)
	}

	list := cs.GET(t, "/v1/call/device/contacts", jwt1)
	if list.Code != 200 {
		t.Fatalf("list: %d %s", list.Code, list.Msg)
	}
	var parsed struct {
		Contacts []struct {
			DeviceID string `json:"device_id"`
		} `json:"contacts"`
	}
	if err := json.Unmarshal(list.Data, &parsed); err != nil {
		t.Fatalf("unmarshal contacts: %v", err)
	}
	found := false
	for _, c := range parsed.Contacts {
		if c.DeviceID == d2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected %s in d1's contact list, got %+v", d2, parsed.Contacts)
	}
}

func TestContacts_AcceptEnforcesLimitForBothDevices(t *testing.T) {
	for _, fullSide := range []string{"initiator", "responder"} {
		t.Run(fullSide, func(t *testing.T) {
			cs := newCallSuite(t)
			cs.cfg.Service.MaxContactsPerDevice = 1
			initiator, responder, existingPeer := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
			cs.seedDevice(t, initiator, 7051)
			cs.seedDevice(t, responder, 7052)
			cs.seedDevice(t, existingPeer, 7053)

			request := cs.POST(t, "/v1/call/device/contacts/request",
				deviceJWT(t, cs.cfg.JWTSecret, initiator),
				map[string]any{"target_device_id": responder})
			if request.Code != 200 {
				t.Fatalf("request: %d %s", request.Code, request.Msg)
			}
			if fullSide == "initiator" {
				cs.seedContact(t, initiator, existingPeer, 7051, 7053, 1)
			} else {
				cs.seedContact(t, responder, existingPeer, 7052, 7053, 1)
			}

			accept := cs.POST(t, "/v1/call/device/contacts/respond",
				deviceJWT(t, cs.cfg.JWTSecret, responder),
				map[string]any{"peer_device_id": initiator, "action": "accept"})
			if accept.Code != apiresp.ErrContactMax {
				t.Fatalf("accept with full %s: code=%d, want %d", fullSide, accept.Code, apiresp.ErrContactMax)
			}
			var status int
			if err := cs.sqlDB.Get(&status,
				`SELECT status FROM call_contact WHERE device_id_a=? AND device_id_b=?`,
				minTestStr(initiator, responder), maxTestStr(initiator, responder)); err != nil {
				t.Fatal(err)
			}
			if status != 0 {
				t.Fatalf("failed accept changed pending status to %d", status)
			}
		})
	}
}

func TestContacts_ConcurrentAcceptCannotExceedLimit(t *testing.T) {
	cs := newCallSuite(t)
	cs.cfg.Service.MaxContactsPerDevice = 1
	responder, initiatorA, initiatorB := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, responder, 7061)
	cs.seedDevice(t, initiatorA, 7062)
	cs.seedDevice(t, initiatorB, 7063)

	for _, initiator := range []string{initiatorA, initiatorB} {
		request := cs.POST(t, "/v1/call/device/contacts/request",
			deviceJWT(t, cs.cfg.JWTSecret, initiator),
			map[string]any{"target_device_id": responder})
		if request.Code != 200 {
			t.Fatalf("request from %s: %d %s", initiator, request.Code, request.Msg)
		}
	}

	type result struct {
		code int
		msg  string
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, initiator := range []string{initiatorA, initiatorB} {
		wg.Add(1)
		go func(peer string) {
			defer wg.Done()
			response := cs.POST(t, "/v1/call/device/contacts/respond",
				deviceJWT(t, cs.cfg.JWTSecret, responder),
				map[string]any{"peer_device_id": peer, "action": "accept"})
			results <- result{code: response.Code, msg: response.Msg}
		}(initiator)
	}
	wg.Wait()
	close(results)

	successes, limited := 0, 0
	for result := range results {
		switch result.code {
		case 200:
			successes++
		case apiresp.ErrContactMax:
			limited++
		default:
			t.Fatalf("unexpected accept result: %d %s", result.code, result.msg)
		}
	}
	if successes != 1 || limited != 1 {
		t.Fatalf("accept results: successes=%d limited=%d", successes, limited)
	}
	var accepted int
	if err := cs.sqlDB.Get(&accepted,
		`SELECT COUNT(*) FROM call_contact
		 WHERE (device_id_a=? OR device_id_b=?) AND status=1`,
		responder, responder); err != nil {
		t.Fatal(err)
	}
	if accepted != 1 {
		t.Fatalf("responder accepted contacts=%d, want 1", accepted)
	}
}

func TestContacts_DeviceDeleteAcceptedAndNotifyPeer(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, d1, 7101)
	cs.seedDevice(t, d2, 7102)
	cs.seedContact(t, d1, d2, 7101, 7102, 1)

	r := cs.DELETE(t, "/v1/call/device/contacts?peer_id="+d2, deviceJWT(t, cs.cfg.JWTSecret, d1))
	if r.Code != 200 {
		t.Fatalf("delete: %d %s", r.Code, r.Msg)
	}
	var status int
	if err := cs.sqlDB.Get(&status,
		`SELECT status FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(d1, d2), maxTestStr(d1, d2)); err != nil {
		t.Fatal(err)
	}
	if status != 3 {
		t.Fatalf("contact status=%d, want deleted(3)", status)
	}
	if msg := cs.broker.findPublished("callers_update", "sn_"+d2); msg == nil {
		t.Fatal("peer did not receive callers_update")
	}

	again := cs.DELETE(t, "/v1/call/device/contacts?peer_id="+d2, deviceJWT(t, cs.cfg.JWTSecret, d1))
	if again.Code != apiresp.ErrContactNotExist {
		t.Fatalf("second delete code=%d, want %d", again.Code, apiresp.ErrContactNotExist)
	}
}

func TestContacts_DeviceDeleteRejectsNonAcceptedStates(t *testing.T) {
	for _, status := range []int{0, 2, 3} {
		t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
			cs := newCallSuite(t)
			d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
			cs.seedDevice(t, d1, 7201+int64(status)*10)
			cs.seedDevice(t, d2, 7202+int64(status)*10)
			cs.seedContact(t, d1, d2, 7201, 7202, status)

			r := cs.DELETE(t, "/v1/call/device/contacts?peer_id="+d2, deviceJWT(t, cs.cfg.JWTSecret, d1))
			if r.Code != apiresp.ErrContactNotExist {
				t.Fatalf("delete status=%d returned code=%d, want %d", status, r.Code, apiresp.ErrContactNotExist)
			}
			var got int
			if err := cs.sqlDB.Get(&got,
				`SELECT status FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(d1, d2), maxTestStr(d1, d2)); err != nil {
				t.Fatal(err)
			}
			if got != status {
				t.Fatalf("status changed from %d to %d", status, got)
			}
		})
	}
}

func TestContacts_SameAccountAutoContactCannotBeDeleted(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, d1, 7301)
	cs.seedDevice(t, d2, 7301)
	jwt1 := deviceJWT(t, cs.cfg.JWTSecret, d1)

	// The first list lazily materializes the same-account auto contact.
	if r := cs.GET(t, "/v1/call/device/contacts", jwt1); r.Code != 200 {
		t.Fatalf("initial list: %d %s", r.Code, r.Msg)
	}
	if r := cs.DELETE(t, "/v1/call/device/contacts?peer_id="+d2, jwt1); r.Code != apiresp.ErrContactProtected {
		t.Fatalf("delete auto contact: code=%d, want %d", r.Code, apiresp.ErrContactProtected)
	}
	var status int
	if err := cs.sqlDB.Get(&status,
		`SELECT status FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(d1, d2), maxTestStr(d1, d2)); err != nil {
		t.Fatal(err)
	}
	if status != 1 {
		t.Fatalf("protected auto contact status=%d, want accepted(1)", status)
	}
	if msg := cs.broker.findPublished("callers_update", "sn_"+d2); msg != nil {
		t.Fatal("rejected deletion should not publish callers_update")
	}
}

func TestContacts_SameAccountRequestRepairsLegacyDeletedAuto(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, d1, 7311)
	cs.seedDevice(t, d2, 7311)
	cs.seedContact(t, d1, d2, 7311, 7311, 3) // row left by a pre-protection server

	readd := cs.POST(t, "/v1/call/device/contacts/request", deviceJWT(t, cs.cfg.JWTSecret, d1), map[string]any{"target_device_id": d2})
	if readd.Code != 200 || dataString(t, readd, "status") != "accepted" {
		t.Fatalf("repair: %d %s data=%s", readd.Code, readd.Msg, string(readd.Data))
	}
	var row struct {
		Status int    `db:"status"`
		Source string `db:"source"`
	}
	if err := cs.sqlDB.Get(&row,
		`SELECT status, source FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(d1, d2), maxTestStr(d1, d2)); err != nil {
		t.Fatal(err)
	}
	if row.Status != 1 || row.Source != "auto" {
		t.Fatalf("repaired contact=%+v, want status=1 source=auto", row)
	}
}

func TestContacts_SameAccountAutoLinked(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, d1, 8001)
	cs.seedDevice(t, d2, 8001) // same account

	jwt1 := deviceJWT(t, cs.cfg.JWTSecret, d1)
	list := cs.GET(t, "/v1/call/device/contacts", jwt1)
	if list.Code != 200 {
		t.Fatalf("list: %d %s", list.Code, list.Msg)
	}
	var parsed struct {
		Contacts []struct {
			DeviceID string `json:"device_id"`
			Source   string `json:"source"`
		} `json:"contacts"`
	}
	if err := json.Unmarshal(list.Data, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	found := false
	for _, c := range parsed.Contacts {
		if c.DeviceID == d2 && c.Source == "auto" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected %s auto-linked in d1's contacts, got %+v", d2, parsed.Contacts)
	}
}

func TestContacts_InternalUnbindHardDeletesAndRebindRestoresAuto(t *testing.T) {
	cs := newCallSuite(t)
	unbound, sibling := uniqueDeviceID(t), uniqueDeviceID(t)
	pendingPeer, rejectedPeer, deletedPeer := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	unrelatedA, unrelatedB := uniqueDeviceID(t), uniqueDeviceID(t)

	cs.seedDevice(t, unbound, 8101)
	cs.seedDevice(t, sibling, 8101)
	cs.seedDevice(t, pendingPeer, 8102)
	cs.seedDevice(t, rejectedPeer, 8103)
	cs.seedDevice(t, deletedPeer, 8104)
	cs.seedDevice(t, unrelatedA, 8105)
	cs.seedDevice(t, unrelatedB, 8106)

	// Materialize the accepted auto contact, then add every other contact state.
	if r := cs.GET(t, "/v1/call/device/contacts", deviceJWT(t, cs.cfg.JWTSecret, unbound)); r.Code != 200 {
		t.Fatalf("materialize auto contact: %d %s", r.Code, r.Msg)
	}
	cs.seedContact(t, unbound, pendingPeer, 8101, 8102, 0)
	cs.seedContact(t, unbound, rejectedPeer, 8101, 8103, 2)
	cs.seedContact(t, unbound, deletedPeer, 8101, 8104, 3)
	cs.seedContact(t, unrelatedA, unrelatedB, 8105, 8106, 1)

	// user-server clears the binding before its outbox calls this endpoint.
	if _, err := cs.sqlDB.Exec(`UPDATE device_bind SET user_id=0 WHERE device_id=?`, unbound); err != nil {
		t.Fatal(err)
	}
	r := cs.POSTInternal(t, "/v1/call/internal/unbind", map[string]any{"device_id": unbound})
	if r.Code != 200 {
		t.Fatalf("internal unbind: %d %s", r.Code, r.Msg)
	}

	var touching int
	if err := cs.sqlDB.Get(&touching,
		`SELECT COUNT(*) FROM call_contact WHERE device_id_a=? OR device_id_b=?`, unbound, unbound); err != nil {
		t.Fatal(err)
	}
	if touching != 0 {
		t.Fatalf("contacts touching unbound device=%d, want 0", touching)
	}
	var unrelated int
	if err := cs.sqlDB.Get(&unrelated,
		`SELECT COUNT(*) FROM call_contact WHERE device_id_a=? AND device_id_b=?`,
		minTestStr(unrelatedA, unrelatedB), maxTestStr(unrelatedA, unrelatedB)); err != nil {
		t.Fatal(err)
	}
	if unrelated != 1 {
		t.Fatalf("unrelated contact count=%d, want 1", unrelated)
	}
	for _, peer := range []string{sibling, pendingPeer, rejectedPeer} {
		if msg := cs.broker.findPublished("callers_update", "sn_"+peer); msg == nil {
			t.Fatalf("expected callers_update for affected peer %s", peer)
		}
	}
	if msg := cs.broker.findPublished("callers_update", "sn_"+deletedPeer); msg != nil {
		t.Fatal("already-deleted peer should not receive callers_update")
	}

	// Rebinding to the original account can now recreate the same-account auto contact.
	if _, err := cs.sqlDB.Exec(`UPDATE device_bind SET user_id=? WHERE device_id=?`, 8101, unbound); err != nil {
		t.Fatal(err)
	}
	if r := cs.GET(t, "/v1/call/device/contacts", deviceJWT(t, cs.cfg.JWTSecret, unbound)); r.Code != 200 {
		t.Fatalf("list after rebind: %d %s", r.Code, r.Msg)
	}
	var restored struct {
		Status int    `db:"status"`
		Source string `db:"source"`
	}
	if err := cs.sqlDB.Get(&restored,
		`SELECT status, source FROM call_contact WHERE device_id_a=? AND device_id_b=?`,
		minTestStr(unbound, sibling), maxTestStr(unbound, sibling)); err != nil {
		t.Fatal(err)
	}
	if restored.Status != 1 || restored.Source != "auto" {
		t.Fatalf("restored contact=%+v, want accepted auto", restored)
	}
}

// unbindRaceRooms answers a second call for the unbinding device right after
// the handler's first room-store access, as a concurrent request would.
type unbindRaceRooms struct {
	*cache.CallRooms
	once     sync.Once
	switchTo func()
}

func (r *unbindRaceRooms) Current(ctx context.Context, device string) (*callservice.Room, error) {
	room, err := r.CallRooms.Current(ctx, device)
	r.once.Do(r.switchTo)
	return room, err
}

func (r *unbindRaceRooms) EndCurrent(ctx context.Context, device string, revision int64) (*callservice.Room, error) {
	r.once.Do(r.switchTo)
	return r.CallRooms.EndCurrent(ctx, device, revision)
}

func TestCall_InternalUnbindEndsRoomAnsweredDuringUnbind(t *testing.T) {
	prefix := "unbind-race-" + fmt.Sprint(time.Now().UnixNano()) + "-"
	device, oldCaller, newCaller := prefix+"device", prefix+"old-caller", prefix+"new-caller"
	oldRoom := callservice.Room{RoomID: prefix + "old", Caller: oldCaller, Targets: []string{device}, CallType: "audio", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	newRoom := callservice.Room{RoomID: prefix + "new", Caller: newCaller, Targets: []string{device}, CallType: "audio", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	var store *cache.CallRooms
	race := &unbindRaceRooms{}
	race.switchTo = func() {
		if _, err := store.Answer(context.Background(), newRoom.RoomID, newCaller, device, false, callservice.DefaultRoomPolicy()); err != nil {
			t.Errorf("concurrent answer: %v", err)
		}
	}
	cs := newCallSuiteWithRooms(t, func(r *cache.CallRooms) callservice.Rooms {
		store, race.CallRooms = r, r
		return race
	})
	cs.seedDevice(t, device, 0)
	ctx := context.Background()
	t.Cleanup(func() {
		for _, id := range []string{oldRoom.RoomID, newRoom.RoomID} {
			n := cs.rdb.LLen(ctx, "call:outbox:room:"+id).Val()
			cs.rdb.Del(ctx, "call:outbox:room:"+id, "room:"+id, "room:"+id+":answered", "room:"+id+":rejected_by")
			cs.rdb.ZRem(ctx, "call:rooms:active", id)
			cs.rdb.ZRem(ctx, "call:outbox:due", id)
			cs.rdb.ZRem(ctx, "call:outbox:age", id)
			cs.rdb.HDel(ctx, "call:outbox:leases", id)
			cs.rdb.HDel(ctx, "call:outbox:attempts", id)
			cs.rdb.DecrBy(ctx, "call:outbox:count", n)
		}
		cs.rdb.Del(ctx, "room:lock:"+device, "room:lock:"+oldCaller, "room:lock:"+newCaller)
	})
	for _, r := range []callservice.Room{oldRoom, newRoom} {
		if existing, err := store.Create(ctx, r, nil, callservice.DefaultRoomPolicy()); err != nil || existing != "" {
			t.Fatalf("create %s: %q %v", r.RoomID, existing, err)
		}
	}
	if _, err := store.Answer(ctx, oldRoom.RoomID, oldCaller, device, false, callservice.DefaultRoomPolicy()); err != nil {
		t.Fatal(err)
	}

	if r := cs.POSTInternal(t, "/v1/call/internal/unbind", map[string]any{"device_id": device}); r.Code != 200 {
		t.Fatalf("internal unbind: %d %s", r.Code, r.Msg)
	}
	if current, err := store.Current(ctx, device); err != nil || current != nil {
		t.Fatalf("unbound device still holds room %+v (err=%v)", current, err)
	}
	if got, err := store.Get(ctx, newRoom.RoomID); err != nil || got != nil {
		t.Fatalf("room answered during unbind survived: %+v %v", got, err)
	}
	msg := cs.broker.findPublished("room_cancel", "sn_"+newCaller)
	if msg == nil || msg.Msg["room_id"] != newRoom.RoomID || msg.Msg["reason"] != "unbound" {
		t.Fatalf("new caller cancel=%+v", msg)
	}
}

func TestDelayedUnbindPreservesReboundCallAndContacts(t *testing.T) {
	cs := newCallSuite(t)
	ctx := context.Background()
	device, peer := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, device, 0)
	cs.seedDevice(t, peer, 8172)
	store := cache.NewCallRooms(cs.rdb)
	calls := callservice.NewService(callPresenceOK, store, mqttc.NewCallNotifier(cs.broker))
	room := callservice.Room{RoomID: "cleanup-" + uniqueDeviceID(t), Caller: device, Targets: []string{peer}, CallType: "audio", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	notify := func() {
		t.Helper()
		if got := cs.POSTInternal(t, "/v1/call/internal/unbind", map[string]any{"device_id": device}); got.Code != 200 {
			t.Fatal(got)
		}
	}
	notify()
	if _, err := cs.sqlDB.Exec(`UPDATE device_bind SET user_id=8173 WHERE device_id=?`, device); err != nil {
		t.Fatal(err)
	}
	cs.seedContact(t, device, peer, 8173, 8172, 1)
	if existing, err := calls.Create(ctx, room, nil); err != nil || existing != "" {
		t.Fatalf("new room %q: %v", existing, err)
	}
	defer func() { _, _ = calls.End(ctx, room.RoomID, device, true, "hangup") }()
	notify()
	// An earlier request might already hold the obsolete SQL snapshot.
	if stale, err := store.EndCurrent(ctx, device, 1); err != nil || stale != nil {
		t.Fatalf("stale room cleanup: %+v %v", stale, err)
	}
	if _, err := mysqlstore.NewCallCleanupStore(cs.sqlDB).DeleteUnboundContacts(ctx, device, 1); err != nil {
		t.Fatal(err)
	}
	got, err := store.Current(ctx, device)
	if err != nil || got == nil || got.RoomID != room.RoomID {
		t.Fatalf("new room lost: %+v %v", got, err)
	}
	var count int
	if err := cs.sqlDB.Get(&count, `SELECT COUNT(*) FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(device, peer), maxTestStr(device, peer)); err != nil || count != 1 {
		t.Fatalf("new contact count=%d err=%v", count, err)
	}
}

func TestCallHangupRouteRenamed(t *testing.T) {
	// /v1/call/leave should return 404, /v1/call/hangup should return 200 or 4xx (not 404)
	cs := newCallSuite(t)
	a := uniqueDeviceID(t)
	cs.seedDevice(t, a, 10001)
	token := deviceJWT(t, cs.cfg.JWTSecret, a)
	client := &http.Client{}

	req, _ := http.NewRequest("POST", cs.callSrv.URL+"/v1/call/leave",
		strings.NewReader(`{"room_id":"nonexistent"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /v1/call/leave: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("/v1/call/leave should be gone (want 404), got %d", resp.StatusCode)
	}
	resp.Body.Close()

	req2, _ := http.NewRequest("POST", cs.callSrv.URL+"/v1/call/hangup",
		strings.NewReader(`{"room_id":"nonexistent"}`))
	req2.Header.Set("Authorization", "Bearer "+token)
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := client.Do(req2)
	if err != nil {
		t.Fatalf("POST /v1/call/hangup: %v", err)
	}
	if resp2.StatusCode == http.StatusNotFound {
		t.Errorf("/v1/call/hangup must exist (got 404)")
	}
	resp2.Body.Close()
}

func TestGetDeviceRoomNotInAny(t *testing.T) {
	cs := newCallSuite(t)
	a := uniqueDeviceID(t)
	cs.seedDevice(t, a, 10002)
	token := deviceJWT(t, cs.cfg.JWTSecret, a)
	r := cs.GET(t, "/v1/call/room", token)
	if r.Code != 200 {
		t.Fatalf("GET /v1/call/room: want code=200, got %d msg=%s", r.Code, r.Msg)
	}
	if len(r.Data) != 0 && string(r.Data) != "null" {
		t.Errorf("GET /v1/call/room: want null data, got %s", r.Data)
	}
}

func TestContacts_UserListByDevice(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	const userID = int64(9001)
	cs.seedDevice(t, d1, userID)
	cs.seedDevice(t, d2, 9002)
	cs.seedContact(t, d1, d2, userID, 9002, 1)

	uJWT := userJWT(t, cs.cfg.JWTSecret, userID)

	// Wrong device (not owned by this user) → business forbidden.
	other := uniqueDeviceID(t)
	cs.seedDevice(t, other, 9999)
	denied := cs.GET(t, "/v1/call/user/contacts?device_id="+other, uJWT)
	if denied.Code != apiresp.ErrForbidden {
		t.Fatalf("want ErrForbidden for non-owned device, got %d %s", denied.Code, denied.Msg)
	}

	list := cs.GET(t, "/v1/call/user/contacts?device_id="+d1, uJWT)
	if list.Code != 200 {
		t.Fatalf("list: %d %s", list.Code, list.Msg)
	}
	var parsed struct {
		Contacts []struct {
			ID       int64  `json:"id"`
			DeviceID string `json:"device_id"`
			Source   string `json:"source"`
		} `json:"contacts"`
	}
	if err := json.Unmarshal(list.Data, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	found := false
	for _, c := range parsed.Contacts {
		if c.DeviceID == d2 && c.ID > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected %s in d1's contact list via user endpoint, got %+v", d2, parsed.Contacts)
	}
}

func TestContacts_UserRequestRejectsSelf(t *testing.T) {
	cs := newCallSuite(t)
	d := uniqueDeviceID(t)
	const userID = int64(9101)
	cs.seedDevice(t, d, userID)

	r := cs.POST(t, "/v1/call/user/contacts/request", userJWT(t, cs.cfg.JWTSecret, userID), map[string]any{
		"device_id": d, "target_device_id": d,
	})
	if r.Code != apiresp.ErrBadParam {
		t.Fatalf("self request code=%d, want %d", r.Code, apiresp.ErrBadParam)
	}
	var count int
	if err := cs.sqlDB.Get(&count, `SELECT COUNT(*) FROM call_contact WHERE device_id_a=? AND device_id_b=?`, d, d); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("self request created %d rows", count)
	}
}

func TestContacts_UserRespondRequiresResponderOwnership(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	const user1, user2 = int64(9201), int64(9202)
	cs.seedDevice(t, d1, user1)
	cs.seedDevice(t, d2, user2)
	jwt1 := userJWT(t, cs.cfg.JWTSecret, user1)
	jwt2 := userJWT(t, cs.cfg.JWTSecret, user2)

	request := cs.POST(t, "/v1/call/user/contacts/request", jwt1, map[string]any{
		"device_id": d1, "target_device_id": d2,
	})
	if request.Code != 200 {
		t.Fatalf("request: %d %s", request.Code, request.Msg)
	}
	if msg := cs.broker.findPublished("callers_update", "sn_"+d2); msg == nil {
		t.Fatal("H5 request target did not receive callers_update")
	} else if msg.Msg["action"] != "request" || msg.Msg["contact_type"] != "device" || msg.Msg["peer_id"] != d1 {
		t.Fatalf("H5 request callers_update payload=%+v", msg.Msg)
	}

	pending := cs.GET(t, "/v1/call/user/contacts/pending", jwt2)
	if pending.Code != 200 {
		t.Fatalf("pending: %d %s", pending.Code, pending.Msg)
	}
	var payload struct {
		Pending []struct {
			ID              int64  `json:"id"`
			Type            string `json:"type"`
			InitiatorDevice string `json:"initiator_device"`
			TargetDevice    string `json:"target_device"`
		} `json:"pending"`
	}
	if err := json.Unmarshal(pending.Data, &payload); err != nil || len(payload.Pending) != 1 || payload.Pending[0].ID == 0 || payload.Pending[0].Type != "device" || payload.Pending[0].InitiatorDevice != d1 || payload.Pending[0].TargetDevice != d2 {
		t.Fatalf("pending payload=%s err=%v", string(pending.Data), err)
	}
	contactID := payload.Pending[0].ID

	forged := cs.POST(t, "/v1/call/user/contacts/respond", jwt1, map[string]any{
		"id": contactID, "action": "accept",
	})
	if forged.Code != apiresp.ErrForbidden {
		t.Fatalf("initiator approved own request: code=%d", forged.Code)
	}

	accepted := cs.POST(t, "/v1/call/user/contacts/respond", jwt2, map[string]any{
		"id": contactID, "action": "accept",
	})
	if accepted.Code != 200 {
		t.Fatalf("responder accept: %d %s", accepted.Code, accepted.Msg)
	}
	if cs.broker.findPublished("callers_update", "sn_"+d1) == nil || cs.broker.findPublished("callers_update", "sn_"+d2) == nil {
		t.Fatal("H5 response did not notify both devices")
	}
}

func TestContacts_UserSameAccountRequestRepairsLegacyDeletedAuto(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	const userID = int64(9301)
	cs.seedDevice(t, d1, userID)
	cs.seedDevice(t, d2, userID)
	cs.seedContact(t, d1, d2, userID, userID, 3)

	r := cs.POST(t, "/v1/call/user/contacts/request", userJWT(t, cs.cfg.JWTSecret, userID), map[string]any{
		"device_id": d1, "target_device_id": d2,
	})
	if r.Code != 200 || dataString(t, r, "status") != "accepted" {
		t.Fatalf("repair: %d %s data=%s", r.Code, r.Msg, string(r.Data))
	}
	var row struct {
		Status int    `db:"status"`
		Source string `db:"source"`
	}
	if err := cs.sqlDB.Get(&row,
		`SELECT status, source FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(d1, d2), maxTestStr(d1, d2)); err != nil {
		t.Fatal(err)
	}
	if row.Status != 1 || row.Source != "auto" {
		t.Fatalf("repaired row=%+v", row)
	}
}

func TestContacts_UserRemarkUsesDeviceAndPeerID(t *testing.T) {
	cs := newCallSuite(t)
	d1 := fmt.Sprintf("V%018d", time.Now().UnixNano()%1_000_000_000_000_000_000)
	d2 := uniqueDeviceID(t)
	d3 := fmt.Sprintf("W%018d", time.Now().UnixNano()%1_000_000_000_000_000_000)
	const user1, user2 = int64(9401), int64(9402)
	cs.seedDevice(t, d1, user1)
	cs.seedDevice(t, d2, user2)
	cs.seedDevice(t, d3, user1)
	cs.seedContact(t, d1, d2, user1, user2, 1)
	openID := "wx-open-" + d1
	wxAppID := "wx-test-" + d1
	t.Cleanup(func() {
		_, _ = cs.sqlDB.Exec(`DELETE FROM voip_user_profile WHERE wx_open_id=? AND wx_app_id=?`, openID, wxAppID)
	})
	if _, err := cs.sqlDB.Exec(`INSERT INTO voip_device_auth (device_id, wx_open_id, wx_app_id) VALUES (?, ?, ?)`, d1, openID, wxAppID); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.sqlDB.Exec(`INSERT INTO voip_device_auth (device_id, wx_open_id, wx_app_id) VALUES (?, ?, ?)`, d3, openID, wxAppID); err != nil {
		t.Fatal(err)
	}
	var deviceContactID int64
	if err := cs.sqlDB.Get(&deviceContactID,
		`SELECT id FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(d1, d2), maxTestStr(d1, d2)); err != nil {
		t.Fatal(err)
	}
	jwt := userJWT(t, cs.cfg.JWTSecret, user1)
	if _, err := cs.sqlDB.Exec(`UPDATE device_bind SET device_name='门口设备' WHERE device_id=?`, d2); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct {
		path, token string
		web         bool
	}{{"/v1/call/user/contacts?device_id=" + d1, jwt, true}, {"/v1/call/device/contacts", deviceJWT(t, cs.cfg.JWTSecret, d1), false}} {
		res := cs.GET(t, entry.path, entry.token)
		if res.Code != 200 {
			t.Fatalf("contacts: %d %s", res.Code, res.Msg)
		}
		var data struct {
			Contacts []map[string]any `json:"contacts"`
		}
		if err := json.Unmarshal(res.Data, &data); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range data.Contacts {
			if item["device_id"] == d2 {
				found = true
				name, present := item["device_name"]
				if entry.web && name != "门口设备" {
					t.Fatalf("visible contact name: %v", item)
				}
				if !entry.web && item["remark"] != "门口设备" {
					t.Fatalf("device contact did not inherit name: %v", item)
				}
				if !entry.web && present {
					t.Fatalf("device response gained a web-only field: %v", item)
				}
			}
		}
		if !found {
			t.Fatal("device contact missing")
		}
	}

	denied := cs.PUT(t, "/v1/call/user/contacts/remark", jwt, map[string]any{
		"device_id": d2, "peer_id": d1, "remark": "越权备注",
	})
	if denied.Code != apiresp.ErrForbidden {
		t.Fatalf("remark for non-owned device: code=%d, want %d", denied.Code, apiresp.ErrForbidden)
	}

	voip := cs.PUT(t, "/v1/call/user/contacts/remark", jwt, map[string]any{
		"device_id": d1, "peer_id": openID, "remark": "微信联系人",
	})
	if voip.Code != 200 {
		t.Fatalf("voip remark: %d %s", voip.Code, voip.Msg)
	}
	voipAgain := cs.PUT(t, "/v1/call/user/contacts/remark", jwt, map[string]any{
		"device_id": d1, "peer_id": openID, "remark": "微信联系人",
	})
	if voipAgain.Code != 200 {
		t.Fatalf("idempotent voip remark: %d %s", voipAgain.Code, voipAgain.Msg)
	}
	var voipRemarks []string
	if err := cs.sqlDB.Select(&voipRemarks,
		`SELECT device_remark FROM voip_device_auth WHERE device_id IN (?, ?) AND wx_open_id=? ORDER BY device_id`,
		d1, d3, openID); err != nil || len(voipRemarks) != 2 ||
		voipRemarks[0] != "微信联系人" || voipRemarks[1] != "" {
		t.Fatalf("independent voip remarks=%v err=%v", voipRemarks, err)
	}
	var profileCount int
	if err := cs.sqlDB.Get(&profileCount, `SELECT COUNT(*) FROM voip_user_profile WHERE wx_open_id=? AND wx_app_id=?`, openID, wxAppID); err != nil || profileCount != 0 {
		t.Fatalf("unexpected global write: count=%d err=%v", profileCount, err)
	}
	if cs.broker.findPublished("callers_update", "sn_"+d1) == nil || cs.broker.findPublished("callers_update", "sn_"+d3) != nil {
		t.Fatal("remark notification must only target the edited device")
	}

	deviceVoip := cs.PUT(t, "/v1/call/device/contacts/remark",
		deviceJWT(t, cs.cfg.JWTSecret, d1), map[string]any{
			"peer_id": openID, "remark": "设备端最后写入",
		})
	if deviceVoip.Code != 200 {
		t.Fatalf("device VoIP remark: %d %s", deviceVoip.Code, deviceVoip.Msg)
	}
	voipRemarks = nil
	if err := cs.sqlDB.Select(&voipRemarks,
		`SELECT device_remark FROM voip_device_auth WHERE device_id IN (?, ?) AND wx_open_id=? ORDER BY device_id`,
		d1, d3, openID); err != nil || len(voipRemarks) != 2 ||
		voipRemarks[0] != "设备端最后写入" || voipRemarks[1] != "" {
		t.Fatalf("device independent voip remarks=%v err=%v", voipRemarks, err)
	}

	device := cs.PUT(t, "/v1/call/user/contacts/remark", jwt, map[string]any{
		"device_id": d1, "peer_id": d2, "remark": "设备联系人",
	})
	if device.Code != 200 {
		t.Fatalf("device remark: %d %s", device.Code, device.Msg)
	}
	deviceAgain := cs.PUT(t, "/v1/call/user/contacts/remark", jwt, map[string]any{
		"device_id": d1, "peer_id": d2, "remark": "设备联系人",
	})
	if deviceAgain.Code != 200 {
		t.Fatalf("idempotent device remark: %d %s", deviceAgain.Code, deviceAgain.Msg)
	}
	tooLong := cs.PUT(t, "/v1/call/user/contacts/remark", jwt, map[string]any{
		"device_id": d1, "peer_id": d2, "remark": strings.Repeat("名", 65),
	})
	if tooLong.Code != apiresp.ErrBadParam {
		t.Fatalf("long remark: code=%d, want %d", tooLong.Code, apiresp.ErrBadParam)
	}
	var remarkA, remarkB string
	if err := cs.sqlDB.QueryRowx(`SELECT remark_a, remark_b FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(d1, d2), maxTestStr(d1, d2)).Scan(&remarkA, &remarkB); err != nil {
		t.Fatal(err)
	}
	got := remarkA
	if d1 != minTestStr(d1, d2) {
		got = remarkB
	}
	if got != "设备联系人" {
		t.Fatalf("device remark=%q", got)
	}

	names := mysqlstore.NewUserStore(cs.sqlDB)
	rename := func(name string) {
		t.Helper()
		if ok, err := names.UpdateDeviceName(context.Background(), user2, d2, name); err != nil || !ok {
			t.Fatalf("rename: ok=%t err=%v", ok, err)
		}
	}
	checkName := func(want string) {
		t.Helper()
		r := cs.GET(t, "/v1/call/device/contacts", deviceJWT(t, cs.cfg.JWTSecret, d1))
		var data struct {
			Contacts []struct {
				ID     string `json:"device_id"`
				Remark string `json:"remark"`
			}
		}
		if err := json.Unmarshal(r.Data, &data); err != nil {
			t.Fatal(err)
		}
		for _, c := range data.Contacts {
			if c.ID == d2 && c.Remark == want {
				return
			}
		}
		t.Fatalf("device contact missing effective name %q", want)
	}
	queued := func() int {
		t.Helper()
		var count int
		if err := cs.sqlDB.Get(&count, "SELECT COUNT(*) FROM voip_remark_outbox WHERE device_id=? AND peer_id=? AND contact_type='device'", d1, d2); err != nil {
			t.Fatal(err)
		}
		return count
	}
	t.Cleanup(func() { _, _ = cs.sqlDB.Exec("DELETE FROM voip_remark_outbox WHERE device_id=? AND peer_id=?", d1, d2) })
	before := queued()
	rename("客厅")
	checkName("设备联系人")
	if queued() != before {
		t.Fatal("explicit remark should suppress rename notification")
	}
	clear := cs.PUT(t, "/v1/call/user/contacts/remark", jwt, map[string]any{"device_id": d1, "peer_id": d2, "remark": ""})
	if clear.Code != 200 {
		t.Fatal(clear)
	}
	checkName("客厅")
	before = queued()
	rename("书房")
	rename("书房")
	checkName("书房")
	if queued() != before+1 {
		t.Fatal("inherited name change should enqueue once")
	}

	deleted := cs.DELETE(t, fmt.Sprintf("/v1/call/user/contacts/%d", deviceContactID), jwt)
	if deleted.Code != 200 {
		t.Fatalf("H5 delete: %d %s", deleted.Code, deleted.Msg)
	}
	var status int
	if err := cs.sqlDB.Get(&status,
		`SELECT status FROM call_contact WHERE device_id_a=? AND device_id_b=?`, minTestStr(d1, d2), maxTestStr(d1, d2)); err != nil {
		t.Fatal(err)
	}
	if status != 3 {
		t.Fatalf("H5 deleted status=%d, want 3", status)
	}
	if cs.broker.findPublished("callers_update", "sn_"+d1) == nil || cs.broker.findPublished("callers_update", "sn_"+d2) == nil {
		t.Fatal("H5 deletion did not notify both devices")
	}
}

func TestDeviceInfoPublishesCalleeAnswered(t *testing.T) {
	cs := newCallSuite(t)
	caller, callee := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, caller, 11001)
	cs.seedDevice(t, callee, 11002)
	cs.seedContact(t, caller, callee, 11001, 11002, 1)
	cs.broker.SetOnline(callee)

	jwtCaller := deviceJWT(t, cs.cfg.JWTSecret, caller)
	jwtCallee := deviceJWT(t, cs.cfg.JWTSecret, callee)

	// 发起呼叫
	r := cs.POST(t, "/v1/call/request", jwtCaller, map[string]any{"targets": []string{callee}, "call_type": "audio"})
	if r.Code != 200 {
		t.Fatalf("call/request: %d %s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")

	// 被叫查到连接信息
	r2 := cs.POST(t, "/v1/call/device/info", jwtCallee, map[string]any{
		"device_id": caller,
		"room_id":   roomID,
		"purpose":   "call",
	})
	if r2.Code != 200 {
		t.Fatalf("call/device/info: want code=200, got %d msg=%s", r2.Code, r2.Msg)
	}
	if dataString(t, r2, "token") == "" {
		t.Fatal("call/device/info: token must be returned")
	}

	info := callResponseData(t, r2)
	if info["call_type"] != "audio" {
		t.Fatal("missing audio call_type")
	}
	checkCallProfiles(t, info, "")
	// 主叫应收到 callee_answered
	msg := cs.broker.findPublished("callee_answered", "sn_"+caller)
	if msg == nil {
		t.Fatal("expected callee_answered published to caller")
		return
	}
	if msg.Msg["call_type"] != "audio" {
		t.Fatal(msg.Msg)
	}
	checkCallProfiles(t, msg.Msg, "")
	if msg.Msg["room_id"] != roomID {
		t.Errorf("callee_answered room_id = %v, want %s", msg.Msg["room_id"], roomID)
	}
	if msg.Msg["callee_id"] != callee {
		t.Errorf("callee_answered callee_id = %v, want %s", msg.Msg["callee_id"], callee)
	}
	if msg.QoS != 1 {
		t.Errorf("callee_answered QoS = %d, want 1", msg.QoS)
	}

	// 清理
	cs.POST(t, "/v1/call/hangup", jwtCaller, map[string]any{"room_id": roomID})
}

// TestRtcToken_FlagsInCall verifies user-server's live-preview token endpoint
// still issues a token while a device is mid device-to-device call, but flags
// it via in_call so H5 can warn the user (see project decision: don't block).
func TestRtcToken_FlagsInCall(t *testing.T) {
	s := newSuite(t)
	email := uniqueEmail()
	seedCode(t, s.rdb, email, "123456")
	r := s.usrPOST(t, "/v1/user/register", "", map[string]string{
		"email": email, "password": "pass1234", "code": "123456",
	})
	if r.Code != 200 {
		t.Fatalf("register: %d %s", r.Code, r.Msg)
	}
	tok := dataString(t, r, "token")
	var reg struct {
		UserID int64 `json:"user_id"`
	}
	if err := json.Unmarshal(r.Data, &reg); err != nil {
		t.Fatalf("unmarshal register data: %v", err)
	}

	deviceID := uniqueDeviceID(t)
	if _, err := s.sqlDB.Exec(
		`INSERT INTO device_pool (device_id, device_key, status) VALUES (?, ?, 1)`,
		deviceID, "key-"+deviceID); err != nil {
		t.Fatalf("seed device_pool: %v", err)
	}
	if _, err := s.sqlDB.Exec(
		`INSERT INTO device_bind (device_id, user_id, assign) VALUES (?, ?, 'dynamic')`,
		deviceID, reg.UserID); err != nil {
		t.Fatalf("seed device_bind: %v", err)
	}

	before := s.usrGET(t, "/v1/user/device/rtc-token?device_id="+deviceID, tok)
	if before.Code != 200 {
		t.Fatalf("rtc-token (not in call): %d %s", before.Code, before.Msg)
	}
	var beforeData struct {
		InCall bool `json:"in_call"`
	}
	if err := json.Unmarshal(before.Data, &beforeData); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if beforeData.InCall {
		t.Fatal("expected in_call=false before any room lock exists")
	}

	if err := s.rdb.Set(context.Background(), "room:lock:"+deviceID, "some-room-id", time.Hour).Err(); err != nil {
		t.Fatalf("set room lock: %v", err)
	}

	after := s.usrGET(t, "/v1/user/device/rtc-token?device_id="+deviceID, tok)
	if after.Code != 200 {
		t.Fatalf("rtc-token (in call): %d %s", after.Code, after.Msg)
	}
	var afterData struct {
		InCall bool   `json:"in_call"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(after.Data, &afterData); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !afterData.InCall {
		t.Fatal("expected in_call=true once room:lock exists")
	}
	if afterData.Token == "" {
		t.Fatal("expected token to still be issued despite in_call=true")
	}
}

// TestGetDeviceRoomWhileInRoom verifies that GET /v1/call/room returns the
// correct room_id, role, status, and call_type while the caller is locked to a room.
func TestGetDeviceRoomWhileInRoom(t *testing.T) {
	cs := newCallSuite(t)
	caller, callee := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, caller, 12001)
	cs.seedDevice(t, callee, 12002)
	cs.seedContact(t, caller, callee, 12001, 12002, 1)
	cs.broker.SetOnline(callee)

	jwtCaller := deviceJWT(t, cs.cfg.JWTSecret, caller)

	// 发起呼叫，创建 room
	r := cs.POST(t, "/v1/call/request", jwtCaller, map[string]any{"targets": []string{callee}, "call_type": "video"})
	if r.Code != 200 {
		t.Fatalf("call/request: want code=200, got %d msg=%s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")
	if roomID == "" {
		t.Fatal("call/request: empty room_id")
	}
	defer cs.POST(t, "/v1/call/hangup", jwtCaller, map[string]any{"room_id": roomID})

	// 查询当前 room
	gr := cs.GET(t, "/v1/call/room", jwtCaller)
	if gr.Code != 200 {
		t.Fatalf("GET /v1/call/room: want code=200, got %d msg=%s", gr.Code, gr.Msg)
	}

	active := callResponseData(t, gr)
	if _, ok := active["answered_by"]; ok {
		t.Fatal(active)
	}
	checkCallProfiles(t, active, "")
	var body struct {
		RoomID   string `json:"room_id"`
		Role     string `json:"role"`
		Status   string `json:"status"`
		CallType string `json:"call_type"`
	}
	if err := json.Unmarshal(gr.Data, &body); err != nil {
		t.Fatalf("unmarshal room data: %v", err)
	}
	if body.RoomID != roomID {
		t.Errorf("room_id = %q, want %q", body.RoomID, roomID)
	}
	if body.Role != "caller" {
		t.Errorf("role = %q, want caller", body.Role)
	}
	if body.Status != "active" {
		t.Errorf("status = %q, want active", body.Status)
	}
	if body.CallType == "" {
		t.Errorf("call_type should not be empty")
	}
}

// TestHangupAnsweredRoomSendsQoS1Cancel verifies that when a room has status=answered
// (callee has called /v1/call/device/info), calling /v1/call/hangup sends a
// room_cancel MQTT message with QoS=1 for acknowledged delivery.
func TestHangupAnsweredRoomSendsQoS1Cancel(t *testing.T) {
	cs := newCallSuite(t)
	caller, callee := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, caller, 13001)
	cs.seedDevice(t, callee, 13002)
	cs.seedContact(t, caller, callee, 13001, 13002, 1)
	cs.broker.SetOnline(callee)

	jwtCaller := deviceJWT(t, cs.cfg.JWTSecret, caller)
	jwtCallee := deviceJWT(t, cs.cfg.JWTSecret, callee)

	// 发起呼叫
	r := cs.POST(t, "/v1/call/request", jwtCaller, map[string]any{"targets": []string{callee}, "call_type": "audio"})
	if r.Code != 200 {
		t.Fatalf("call/request: want code=200, got %d msg=%s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")

	// 被叫接听 → room status 变为 answered
	r2 := cs.POST(t, "/v1/call/device/info", jwtCallee, map[string]any{
		"device_id": caller,
		"room_id":   roomID,
		"purpose":   "call",
	})
	if r2.Code != 200 {
		t.Fatalf("call/device/info: want code=200, got %d msg=%s", r2.Code, r2.Msg)
	}

	// Answered rooms also require acknowledged notification delivery.
	r3 := cs.POST(t, "/v1/call/hangup", jwtCaller, map[string]any{"room_id": roomID})
	if r3.Code != 200 {
		t.Fatalf("call/hangup: want code=200, got %d msg=%s", r3.Code, r3.Msg)
	}

	msg := cs.broker.findPublished("room_cancel", "sn_"+callee)
	if msg == nil {
		t.Fatal("expected room_cancel published to callee after hangup")
		return
	}
	if msg.Msg["reason"] != "hangup" {
		t.Errorf("room_cancel reason = %v, want hangup", msg.Msg["reason"])
	}
	if msg.QoS != 1 {
		t.Errorf("room_cancel QoS = %d, want 1 (room was answered)", msg.QoS)
	}
}

// ── 新增测试 ──────────────────────────────────────────────────────────────────

// TestCall_CallerCancel verifies POST /v1/call/cancel before answer.
func TestCall_CallerCancel(t *testing.T) {
	cs := newCallSuite(t)
	caller, callee := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, caller, 14001)
	cs.seedDevice(t, callee, 14002)
	cs.seedContact(t, caller, callee, 14001, 14002, 1)
	cs.broker.SetOnline(callee)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, caller)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{callee}, "call_type": "audio"})
	if r.Code != 200 {
		t.Fatalf("call/request: %d %s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")

	// callee does NOT answer — caller cancels
	r2 := cs.POST(t, "/v1/call/cancel", jwtA, map[string]any{"room_id": roomID})
	if r2.Code != 200 {
		t.Fatalf("call/cancel: want code=200, got %d msg=%s", r2.Code, r2.Msg)
	}
	if cs.roomIDForLock(t, caller) != "" {
		t.Fatal("expected caller lock released after cancel")
	}
	msg := cs.broker.findPublished("room_cancel", "sn_"+callee)
	if msg == nil || msg.Msg["reason"] != "cancel" {
		t.Fatalf("expected room_cancel{cancel} to callee, got %+v", msg)
	}
}

// TestCall_CalleeReject verifies that a reject doesn't release the room
// while other targets remain pending.
func TestCall_CalleeReject(t *testing.T) {
	cs := newCallSuite(t)
	caller, c1, c2 := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, caller, 15001)
	cs.seedDevice(t, c1, 15002)
	cs.seedDevice(t, c2, 15003)
	cs.seedContact(t, caller, c1, 15001, 15002, 1)
	cs.seedContact(t, caller, c2, 15001, 15003, 1)
	cs.broker.SetOnline(c1)
	cs.broker.SetOnline(c2)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, caller)
	jwtC1 := deviceJWT(t, cs.cfg.JWTSecret, c1)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{c1, c2}, "call_type": "video"})
	if r.Code != 200 {
		t.Fatalf("call/request: %d %s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")

	// c1 rejects — room should NOT be released (c2 still pending)
	r2 := cs.POST(t, "/v1/call/reject", jwtC1, map[string]any{"room_id": roomID, "reason": "busy"})
	if r2.Code != 200 {
		t.Fatalf("call/reject: %d %s", r2.Code, r2.Msg)
	}
	if msg := cs.broker.findPublished("call_reject", "sn_"+caller); msg == nil {
		t.Fatal("expected call_reject published to caller")
	}
	if cs.roomIDForLock(t, caller) != roomID {
		t.Fatal("room should still be active after partial reject")
	}
}

// TestCall_AllRejectReleasesRoom verifies when all targets reject, room is released.
func TestCall_AllRejectReleasesRoom(t *testing.T) {
	cs := newCallSuite(t)
	caller, c1, c2 := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, caller, 16001)
	cs.seedDevice(t, c1, 16002)
	cs.seedDevice(t, c2, 16003)
	cs.seedContact(t, caller, c1, 16001, 16002, 1)
	cs.seedContact(t, caller, c2, 16001, 16003, 1)
	cs.broker.SetOnline(c1)
	cs.broker.SetOnline(c2)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, caller)
	jwtC1 := deviceJWT(t, cs.cfg.JWTSecret, c1)
	jwtC2 := deviceJWT(t, cs.cfg.JWTSecret, c2)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{c1, c2}, "call_type": "audio"})
	if r.Code != 200 {
		t.Fatalf("call/request: %d %s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")

	cs.POST(t, "/v1/call/reject", jwtC1, map[string]any{"room_id": roomID, "reason": "busy"})
	cs.POST(t, "/v1/call/reject", jwtC2, map[string]any{"room_id": roomID, "reason": "decline"})

	msg := cs.broker.findPublished("room_cancel", "sn_"+caller)
	if msg == nil || msg.Msg["reason"] != "all_rejected" {
		t.Fatalf("expected room_cancel{all_rejected} to caller, got %+v", msg)
	}
	if cs.roomIDForLock(t, caller) != "" {
		t.Fatal("expected room fully released after all rejected")
	}
}

// TestCall_CannotCallSelf verifies calling yourself is rejected.
func TestCall_CannotCallSelf(t *testing.T) {
	cs := newCallSuite(t)
	d := uniqueDeviceID(t)
	cs.seedDevice(t, d, 17001)
	cs.broker.SetOnline(d)

	jwtD := deviceJWT(t, cs.cfg.JWTSecret, d)
	r := cs.POST(t, "/v1/call/request", jwtD, map[string]any{"targets": []string{d}, "call_type": "video"})
	if r.Code != 40000 {
		t.Fatalf("want 40000 cannot call self, got %d msg=%s", r.Code, r.Msg)
	}
}

// TestCall_CannotCallNonContact verifies calling a non-contact is rejected.
func TestCall_CannotCallNonContact(t *testing.T) {
	cs := newCallSuite(t)
	a, b := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 18001)
	cs.seedDevice(t, b, 18002)
	cs.broker.SetOnline(b)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)
	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b}, "call_type": "video"})
	if r.Code != 40205 {
		t.Fatalf("want 40205 contact not exist, got %d msg=%s", r.Code, r.Msg)
	}
}

// TestCall_HangupByCallee verifies the answered callee can hang up.
func TestCall_HangupByCallee(t *testing.T) {
	cs := newCallSuite(t)
	caller, callee := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, caller, 19001)
	cs.seedDevice(t, callee, 19002)
	cs.seedContact(t, caller, callee, 19001, 19002, 1)
	cs.broker.SetOnline(callee)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, caller)
	jwtB := deviceJWT(t, cs.cfg.JWTSecret, callee)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{callee}, "call_type": "video"})
	if r.Code != 200 {
		t.Fatalf("call/request: %d %s", r.Code, r.Msg)
	}
	roomID := dataString(t, r, "room_id")

	r2 := cs.POST(t, "/v1/call/device/info", jwtB, map[string]any{"device_id": caller, "room_id": roomID, "purpose": "call"})
	if r2.Code != 200 {
		t.Fatalf("call/device/info: %d %s", r2.Code, r2.Msg)
	}

	r3 := cs.POST(t, "/v1/call/hangup", jwtB, map[string]any{"room_id": roomID})
	if r3.Code != 200 {
		t.Fatalf("call/hangup by callee: %d %s", r3.Code, r3.Msg)
	}
	if cs.roomIDForLock(t, caller) != "" || cs.roomIDForLock(t, callee) != "" {
		t.Fatal("expected both locks released after callee hangup")
	}
	msg := cs.broker.findPublished("room_cancel", "sn_"+caller)
	if msg == nil || msg.Msg["reason"] != "hangup" {
		t.Fatalf("expected room_cancel{hangup} to caller, got %+v", msg)
	}
}

// TestCall_InvalidCallType verifies invalid call_type is rejected.
func TestCall_InvalidCallType(t *testing.T) {
	cs := newCallSuite(t)
	a, b := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 20001)
	cs.seedDevice(t, b, 20002)
	cs.seedContact(t, a, b, 20001, 20002, 1)
	cs.broker.SetOnline(b)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)
	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b}, "call_type": "text"})
	if r.Code != 40000 {
		t.Fatalf("want 40000 invalid call_type, got %d msg=%s", r.Code, r.Msg)
	}
}

// TestCall_EmptyTargets verifies empty targets is rejected.
func TestCall_EmptyTargets(t *testing.T) {
	cs := newCallSuite(t)
	a := uniqueDeviceID(t)
	cs.seedDevice(t, a, 21001)
	jwtA := deviceJWT(t, cs.cfg.JWTSecret, a)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{}, "call_type": "video"})
	if r.Code != 40000 {
		t.Fatalf("want 40000 empty targets, got %d msg=%s", r.Code, r.Msg)
	}
}

// TestCall_OnlyCallerCanCancel verifies only the caller can cancel.
func TestCall_OnlyCallerCanCancel(t *testing.T) {
	cs := newCallSuite(t)
	caller, callee := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, caller, 22001)
	cs.seedDevice(t, callee, 22002)
	cs.seedContact(t, caller, callee, 22001, 22002, 1)
	cs.broker.SetOnline(callee)

	jwtA := deviceJWT(t, cs.cfg.JWTSecret, caller)
	jwtB := deviceJWT(t, cs.cfg.JWTSecret, callee)

	r := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{callee}, "call_type": "audio"})
	roomID := dataString(t, r, "room_id")

	r2 := cs.POST(t, "/v1/call/cancel", jwtB, map[string]any{"room_id": roomID})
	if r2.Code != apiresp.ErrForbidden {
		t.Fatalf("want %d forbidden, got %d msg=%s", apiresp.ErrForbidden, r2.Code, r2.Msg)
	}
}

// TestContacts_RejectRequest verifies rejecting a contact request.
func TestContacts_RejectRequest(t *testing.T) {
	cs := newCallSuite(t)
	d1, d2 := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, d1, 23001)
	cs.seedDevice(t, d2, 23002)

	jwt1 := deviceJWT(t, cs.cfg.JWTSecret, d1)
	jwt2 := deviceJWT(t, cs.cfg.JWTSecret, d2)

	cs.POST(t, "/v1/call/device/contacts/request", jwt1, map[string]any{"target_device_id": d2})

	r2 := cs.POST(t, "/v1/call/device/contacts/respond", jwt2, map[string]any{"peer_device_id": d1, "action": "reject"})
	if r2.Code != 200 {
		t.Fatalf("respond reject: %d %s", r2.Code, r2.Msg)
	}

	list := cs.GET(t, "/v1/call/device/contacts", jwt1)
	if list.Code != 200 {
		t.Fatalf("list: %d %s", list.Code, list.Msg)
	}
	var parsed struct {
		Contacts []struct {
			DeviceID string `json:"device_id"`
		} `json:"contacts"`
	}
	if err := json.Unmarshal(list.Data, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, c := range parsed.Contacts {
		if c.DeviceID == d2 {
			t.Fatal("rejected contact should not appear in list")
		}
	}
}

func TestCall_AnswerFailureAndResponseRetry(t *testing.T) {
	cs := newCallSuite(t)
	a, b, c := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 1001)
	cs.seedDevice(t, b, 1002)
	cs.seedContact(t, a, b, 1001, 1002, 1)
	cs.broker.SetOnline(b)
	cs.seedDevice(t, c, 1003)
	cs.seedContact(t, b, c, 1002, 1003, 1)
	cs.broker.SetOnline(c)
	jwtA, jwtB := deviceJWT(t, cs.cfg.JWTSecret, a), deviceJWT(t, cs.cfg.JWTSecret, b)
	old := cs.POST(t, "/v1/call/request", jwtB, map[string]any{"targets": []string{c}, "call_type": "audio"})
	oldRoomID := dataString(t, old, "room_id")
	created := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b}, "call_type": "audio"})
	roomID := dataString(t, created, "room_id")
	body := map[string]any{"device_id": a, "room_id": roomID, "purpose": "call"}
	if _, err := cs.sqlDB.Exec(`DELETE FROM device_pool WHERE device_id=?`, a); err != nil {
		t.Fatal(err)
	}
	failed := cs.POST(t, "/v1/call/device/info", jwtB, body)
	if failed.Code == 200 {
		t.Fatal("expected credential failure")
	}
	if msg := cs.broker.findPublished("callee_answered", "sn_"+a); msg != nil {
		t.Error("announced answer before credentials were available")
	}
	if got := cs.roomIDForLock(t, b); got != oldRoomID {
		t.Fatalf("credential failure switched existing room: %s", got)
	}
	if msg := cs.broker.findPublished("room_cancel", "sn_"+c); msg != nil {
		t.Error("credential failure cancelled old peer")
	}
	cs.seedDevice(t, a, 1001)
	for i := 0; i < 2; i++ {
		response := cs.POST(t, "/v1/call/device/info", jwtB, body)
		if response.Code != 200 {
			t.Fatalf("retry %d: code=%d", i, response.Code)
		}
	}
	if got := cs.roomIDForLock(t, b); got != roomID {
		t.Fatalf("successful retry did not switch room: %s", got)
	}
	if exists := cs.rdb.Exists(context.Background(), "room:"+oldRoomID).Val(); exists != 0 {
		t.Fatal("old room survived successful switch")
	}
}
func TestCall_DuplicateTargetsAndIndependentNames(t *testing.T) {
	cs := newCallSuite(t)
	a, b, c := uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
	for i, id := range []string{a, b, c} {
		cs.seedDevice(t, id, int64(1001+i))
		cs.broker.SetOnline(id)
	}
	cs.seedContact(t, a, b, 1001, 1002, 1)
	cs.seedContact(t, a, c, 1001, 1003, 1)
	jwtA, jwtB, jwtC := deviceJWT(t, cs.cfg.JWTSecret, a), deviceJWT(t, cs.cfg.JWTSecret, b), deviceJWT(t, cs.cfg.JWTSecret, c)
	remark := cs.PUT(t, "/v1/call/device/contacts/remark", jwtB, map[string]any{"peer_id": a, "remark": "private-name-for-b"})
	if remark.Code != 200 {
		t.Fatal(remark)
	}
	result := cs.POST(t, "/v1/call/request", jwtA, map[string]any{"targets": []string{b, b, c}, "call_type": "audio"})
	if result.Code != 200 {
		t.Fatal(result)
	}
	id := dataString(t, result, "room_id")
	if own := cs.broker.findPublished("call_incoming", "sn_"+b); own == nil || own.Msg["caller_name"] != "private-name-for-b" {
		t.Errorf("b did not receive its own remark: %+v", own)
	}
	cs.broker.mu.Lock()
	incomingCount := 0
	for _, message := range cs.broker.published {
		if message.Type == "call_incoming" && message.Topic == "device/sn_"+b+"/cmd" {
			incomingCount++
		}
	}
	cs.broker.mu.Unlock()
	if incomingCount != 1 {
		t.Errorf("duplicate target notified %d times", incomingCount)
	}
	msg := cs.broker.findPublished("call_incoming", "sn_"+c)
	if msg == nil || msg.Msg["caller_name"] != a {
		t.Errorf("c received another recipient's private name: %+v", msg)
	}
	for _, tok := range []string{jwtB, jwtC} {
		response := cs.POST(t, "/v1/call/reject", tok, map[string]any{"room_id": id})
		if response.Code != 200 {
			t.Fatal(response)
		}
	}
	if lock := cs.roomIDForLock(t, a); lock != "" {
		t.Errorf("all distinct targets rejected but caller remains locked: %s", lock)
	}
}

func TestCall_HangupPublishFailureRecoversAfterRestart(t *testing.T) {
	cs := newCallSuite(t)
	a, b := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 19001)
	cs.seedDevice(t, b, 19002)
	cs.seedContact(t, a, b, 19001, 19002, 1)
	cs.broker.SetOnline(b)
	token := deviceJWT(t, cs.cfg.JWTSecret, a)
	r := cs.POST(t, "/v1/call/request", token, map[string]any{"targets": []string{b}, "call_type": "audio"})
	if r.Code != 200 {
		t.Fatal(r)
	}
	roomID := dataString(t, r, "room_id")
	cs.broker.mu.Lock()
	cs.broker.publishErr = errors.New("broker unavailable")
	cs.broker.mu.Unlock()
	r = cs.POST(t, "/v1/call/hangup", token, map[string]any{"room_id": roomID})
	if r.Code != 200 {
		t.Fatal(r)
	}
	if cs.roomIDForLock(t, a) != "" {
		t.Fatal("hangup did not release room")
	}
	if cs.broker.findPublished("room_cancel", "sn_"+b) != nil {
		t.Fatal("failed publish was delivered")
	}
	if n, err := cs.rdb.LLen(context.Background(), "call:outbox:room:"+roomID).Result(); err != nil || n != 1 {
		t.Fatalf("pending=%d err=%v", n, err)
	}
	repeated := cs.POST(t, "/v1/call/hangup", token, map[string]any{"room_id": roomID})
	if repeated.Code == 200 {
		t.Fatal("deleted room unexpectedly exists")
	}
	cs.broker.mu.Lock()
	cs.broker.publishErr = nil
	cs.broker.mu.Unlock()
	if err := cs.rdb.ZAdd(context.Background(), "call:outbox:due", redis.Z{Score: 0, Member: roomID}).Err(); err != nil {
		t.Fatal(err)
	}
	restarted := callservice.NewService(callPresenceOK, cache.NewCallRooms(cs.rdb), mqttc.NewCallNotifier(cs.broker))
	if err := restarted.Dispatch(context.Background(), 128); err != nil {
		t.Fatal(err)
	}
	if msg := cs.broker.findPublished("room_cancel", "sn_"+b); msg == nil || msg.Msg["reason"] != "hangup" {
		t.Fatalf("recovered notification: %+v", msg)
	}
	if n, err := cs.rdb.LLen(context.Background(), "call:outbox:room:"+roomID).Result(); err != nil || n != 0 {
		t.Fatalf("pending=%d err=%v", n, err)
	}
}

func TestCallLateProofRequiredOnRetry(t *testing.T) {
	cs := newCallSuite(t)
	a, b := uniqueDeviceID(t), uniqueDeviceID(t)
	cs.seedDevice(t, a, 1001)
	cs.seedDevice(t, b, 1002)
	cs.seedContact(t, a, b, 1001, 1002, 1)
	cs.broker.SetOnline(b)
	caller, callee := deviceJWT(t, cs.cfg.JWTSecret, a), deviceJWT(t, cs.cfg.JWTSecret, b)
	id := dataString(t, cs.POST(t, "/v1/call/request", caller, map[string]any{"targets": []string{b}, "call_type": "audio"}), "room_id")
	defer cs.POST(t, "/v1/call/hangup", caller, map[string]any{"room_id": id})
	cs.sqlDB.MustExec(`INSERT INTO device_profile(device_id,profile) VALUES(?, '{"call":{"connection_proof_v1":true,"future":1}}')`, a)
	defer cs.sqlDB.Exec("DELETE FROM device_profile WHERE device_id=?", a)
	answer := func(offered bool) *apiResp {
		return cs.POST(t, "/v1/call/device/info", callee, map[string]any{"device_id": a, "room_id": id, "purpose": "call", "connection_proof": offered})
	}
	grant := dataString(t, answer(true), "call_grant")
	if grant == "" {
		t.Fatal("missing grant")
	}
	cs.sqlDB.MustExec("DELETE FROM device_profile WHERE device_id=?", a)
	if r := answer(false); r.Code != 40300 {
		t.Fatalf("weaker retry: %d", r.Code)
	}
	claim := func(connection string) int {
		return cs.POST(t, "/v1/call/device/connection/claim", caller, map[string]any{"room_id": id, "call_grant": grant, "connection_id": strings.Repeat(connection, 32)}).Code
	}
	if claim("a") != 200 || claim("a") != 200 || claim("b") != 40300 {
		t.Fatal("connection fence changed")
	}
}

func callResponseData(t *testing.T, r *apiResp) map[string]any {
	t.Helper()
	var data map[string]any
	if r.Code != 200 || json.Unmarshal(r.Data, &data) != nil || data == nil {
		t.Fatalf("invalid call response code=%d msg=%s", r.Code, r.Msg)
	}
	return data
}

func checkCallProfiles(t *testing.T, data map[string]any, want string) {
	t.Helper()
	p, present := data["profiles"]
	if want == "" {
		if present {
			t.Fatalf("unexpected profiles: %v", p)
		}
		return
	}
	var expected any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p, expected) {
		t.Fatalf("profiles=%v want %s", p, want)
	}
}

type unavailableProfiles struct{}

func (unavailableProfiles) GetCallProfiles(context.Context, []string) (map[string]*deviceprofile.CallProfiles, error) {
	return nil, context.DeadlineExceeded
}

func TestCall_VideoProfilesPropagationAndFallbacks(t *testing.T) {
	for _, mode := range []string{"stored", "unavailable", "unset"} {
		t.Run(mode, func(t *testing.T) {
			cs := newCallSuiteWithLookup(t, func(r *cache.CallRooms) callservice.Rooms { return r }, func(db *sqlx.DB) callhandler.CallProfileLookup {
				switch mode {
				case "unavailable":
					return unavailableProfiles{}
				case "unset":
					return nil
				default:
					return mysqlstore.NewCallProfileStore(db)
				}
			})
			caller, winner, audio, legacy, missing := fmt.Sprintf("C%d", time.Now().UnixNano()), uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t), uniqueDeviceID(t)
			jwt := func(id string) string { return deviceJWT(t, cs.cfg.JWTSecret, id) }
			cs.seedDevice(t, caller, 29100)
			for i, id := range []string{winner, audio, legacy, missing} {
				user := int64(29101 + i)
				cs.seedDevice(t, id, user)
				cs.seedContact(t, caller, id, 29100, user, 1)
				cs.broker.SetOnline(id)
			}
			for id, raw := range map[string]string{
				caller: `{"call":{"up_video_mt":["h265","h264"],"down_video_mt":"mjpeg"}}`,
				winner: `{"call":{"up_video_mt":"mjpeg","down_video_mt":"h265/h264"}}`,
				audio:  `{"call":{"up_audio_mt":["opus"]}}`,
				legacy: `{"call":{"connection_proof_v1":true}}`,
			} {
				if _, err := cs.sqlDB.Exec("INSERT INTO device_profile(device_id,profile) VALUES(?,?)", id, raw); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := cs.sqlDB.Exec("INSERT INTO voip_device_auth(device_id,wx_open_id,wx_app_id) VALUES(?,?,?)", caller, "wx-test", "app-test"); err != nil {
				t.Fatal(err)
			}
			var callerProfile, winnerProfile, audioProfile string
			if mode == "stored" {
				callerProfile = `{"call":{"up_video_mt":["h265","h264"],"down_video_mt":["mjpeg"]}}`
				winnerProfile = `{"call":{"up_video_mt":["mjpeg"],"down_video_mt":["h265","h264"]}}`
				audioProfile = `{"call":{"up_video_mt":[],"down_video_mt":[]}}`
			}
			contacts := callResponseData(t, cs.GET(t, "/v1/call/device/contacts", jwt(caller)))["contacts"].([]any)
			want := map[string]string{winner: winnerProfile, audio: audioProfile, legacy: "", missing: "", "wx-test": ""}
			for _, entry := range contacts {
				item := entry.(map[string]any)
				id := item["device_id"].(string)
				expected, ok := want[id]
				if !ok || (id == "wx-test") != (item["type"] == "voip") {
					t.Fatal(item)
				}
				checkCallProfiles(t, item, expected)
				delete(want, id)
			}
			if len(want) != 0 {
				t.Fatalf("missing contacts: %v", want)
			}
			// Force both notification kinds through Redis and a fresh dispatcher.
			failPublish := func() {
				if mode == "stored" {
					cs.broker.mu.Lock()
					cs.broker.failedID = ""
					cs.broker.publishErr = errors.New("offline")
					cs.broker.mu.Unlock()
				}
			}
			failPublish()
			request := callResponseData(t, cs.POST(t, "/v1/call/request", jwt(caller), map[string]any{"targets": []string{audio, winner}, "call_type": "video"}))
			room := request["room_id"].(string)
			defer cs.POST(t, "/v1/call/hangup", jwt(caller), map[string]any{"room_id": room})
			recoverNotification := func(kind, target, profile string) map[string]any {
				t.Helper()
				var failedID string
				if mode == "stored" {
					cs.broker.mu.Lock()
					failedID = cs.broker.failedID
					cs.broker.publishErr = nil
					cs.broker.mu.Unlock()
					if failedID == "" || cs.broker.findPublished(kind, target) != nil {
						t.Fatal("expected pending " + kind)
					}
					ctx := context.Background()
					if err := cs.rdb.ZAdd(ctx, "call:outbox:due", redis.Z{Score: 0, Member: room}).Err(); err != nil {
						t.Fatal(err)
					}
					notifier := mqttc.NewCallNotifier(cs.broker)
					notifier.SetCallProfiles(mysqlstore.NewCallProfileStore(cs.sqlDB))
					if err := callservice.NewService(callPresenceOK, cache.NewCallRooms(cs.rdb), notifier).Dispatch(ctx, 128); err != nil {
						t.Fatal(err)
					}
					if n, err := cs.rdb.LLen(ctx, "call:outbox:room:"+room).Result(); err != nil || n != 0 {
						t.Fatalf("pending=%d err=%v", n, err)
					}
				}
				msg := cs.broker.findPublished(kind, target)
				if msg == nil || msg.Msg["call_type"] != "video" || msg.Msg["room_id"] != room || failedID != "" && msg.ID != failedID {
					t.Fatalf("%s: %+v failed ID=%s", kind, msg, failedID)
				}
				checkCallProfiles(t, msg.Msg, profile)
				return msg.Msg
			}
			recoverNotification("call_incoming", audio, callerProfile)
			current := func(id string) map[string]any { return callResponseData(t, cs.GET(t, "/v1/call/room", jwt(id))) }
			active := current(caller)
			if _, ok := active["answered_by"]; ok || active["status"] != "active" {
				t.Fatal(active)
			}
			checkCallProfiles(t, active, "")
			failPublish()
			answer := func(id string) *apiResp {
				return cs.POST(t, "/v1/call/device/info", jwt(id), map[string]any{"device_id": caller, "room_id": room, "purpose": "call"})
			}
			info := callResponseData(t, answer(winner))
			if info["call_type"] != "video" || info["device_id"] != caller || info["token"] == nil {
				t.Fatal("invalid answer")
			}
			checkCallProfiles(t, info, callerProfile)
			if r := answer(audio); r.Code != 40210 {
				t.Fatalf("loser code=%d", r.Code)
			}
			for id, profile := range map[string]string{caller: winnerProfile, winner: callerProfile} {
				data := current(id)
				if data["answered_by"] != winner || data["status"] != "answered" {
					t.Fatal(data)
				}
				checkCallProfiles(t, data, profile)
			}
			if msg := recoverNotification("callee_answered", caller, winnerProfile); msg["callee_id"] != winner {
				t.Fatal(msg)
			}
		})
	}
}

func callPresenceOK(context.Context) (bool, error) { return true, nil }

func TestCall_RoomLockRecovery(t *testing.T) {
	for _, scenario := range []string{"ring_timeout", "caller_offline", "callee_offline", "both_offline", "alternating", "degraded", "disabled", "hangup_race"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			cs := newCallSuite(t)
			a, b := uniqueDeviceID(t), uniqueDeviceID(t)
			cs.seedDevice(t, a, 1001)
			cs.seedDevice(t, b, 1002)
			cs.seedContact(t, a, b, 1001, 1002, 1)
			p := callservice.RoomPolicy{RingTTL: 300 * time.Millisecond, AnsweredTTL: time.Minute, OfflineGrace: 150 * time.Millisecond, ReapInterval: 5 * time.Millisecond}
			configure := func(s *callservice.Service) {
				t.Helper()
				if err := s.UpdateRoomPolicy(p); err != nil {
					t.Fatal(err)
				}
			}
			configure(cs.calls)
			online := func(device string, on bool) {
				t.Helper()
				key := "online:sn_" + device
				if on {
					if err := cs.rdb.Set(ctx, key, "1", time.Minute).Err(); err != nil {
						t.Fatal(err)
					}
				} else if err := cs.rdb.Del(ctx, key).Err(); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { cs.rdb.Del(ctx, "online:sn_"+a, "online:sn_"+b) })
			for _, device := range []string{a, b} {
				cs.broker.SetOnline(device)
				online(device, true)
			}
			post := func(device, path string, body map[string]any) *apiResp {
				t.Helper()
				r := cs.POST(t, "/v1/call/"+path, deviceJWT(t, cs.cfg.JWTSecret, device), body)
				if r.Code != 200 {
					t.Fatalf("%s code=%d msg=%s", path, r.Code, r.Msg)
				}
				return r
			}
			request := func(from, to string) string {
				t.Helper()
				return dataString(t, post(from, "request", map[string]any{"targets": []string{to}, "call_type": "audio"}), "room_id")

			}
			id := request(a, b)
			key := "room:" + id
			due := func() {
				t.Helper()
				if err := cs.rdb.ZAddXX(ctx, "call:rooms:active", redis.Z{Member: id, Score: -1}).Err(); err != nil {
					t.Fatal(err)
				}
				if score, err := cs.rdb.ZScore(ctx, "call:rooms:active", id).Result(); err != nil || score != -1 {
					t.Fatal("missing active index", score, err)
				}
			}
			check := func() { t.Helper(); due(); cs.calls.ReapOnce(ctx) }
			locked := func() {
				t.Helper()
				if cs.roomIDForLock(t, a) != id || cs.roomIDForLock(t, b) != id {
					t.Fatal("premature release")
				}
			}
			if scenario == "ring_timeout" {
				check()
				if ttl := cs.rdb.PTTL(ctx, key).Val(); ttl <= 0 || ttl > p.RingTTL {
					t.Fatal(ttl)
				}
				time.Sleep(p.RingTTL + 10*time.Millisecond)
				check()
			} else {
				post(b, "device/info", map[string]any{"device_id": a, "room_id": id, "purpose": "call"})
				locked()
				check()
				if ttl := cs.rdb.PTTL(ctx, key).Val(); ttl <= p.RingTTL || ttl > p.AnsweredTTL {
					t.Fatal(ttl)
				}
				if scenario == "callee_offline" || scenario == "both_offline" {
					online(b, false)
				}
				if scenario != "callee_offline" {
					online(a, false)
				}
				check()
				locked()
				field := "caller_offline_since"
				if scenario == "callee_offline" {
					field = "callee_offline_since"
				}
				if !cs.rdb.HExists(ctx, key, field).Val() {
					t.Fatal("missing first observation")
				}
				// Advance the observed outage without relying on scheduling between requests.
				if err := cs.rdb.HSet(ctx, key, field, 1).Err(); err != nil {
					t.Fatal(err)
				}
				switch scenario {
				case "alternating":
					online(a, true)
					online(b, false)
					check()
					locked()
					if cs.rdb.HExists(ctx, key, field).Val() || !cs.rdb.HExists(ctx, key, "callee_offline_since").Val() {
						t.Fatal("outages merged")
					}
					online(b, true)
					check()
					locked()
					if cs.rdb.HExists(ctx, key, "callee_offline_since").Val() {
						t.Fatal("recovery not recorded")
					}
					return
				case "disabled":
					p.OfflineGrace = 0
					configure(cs.calls)
					check()
					locked()
					if cs.rdb.HExists(ctx, key, field).Val() {
						t.Fatal("disabled timer retained")
					}
					return
				case "degraded":
					due()
					for _, probe := range []callservice.PresenceProbe{
						callservice.NewPresenceProbe(func(context.Context) error { return errors.New("broker disconnected") }, callPresenceOK),
						callservice.NewPresenceProbe(func(context.Context) error { return nil }, redisview.DeviceList{Client: cs.rdb}.CoversMissing),
						func(context.Context) (bool, error) { return false, errors.New("redis unavailable") },
					} {
						s := callservice.NewService(probe, cache.NewCallRooms(cs.rdb), mqttc.NewCallNotifier(cs.broker))
						configure(s)
						s.ReapOnce(ctx)
						locked()
						if s.Metrics()["call_reap_skipped_total"] != 1 {
							t.Fatal(s.Metrics())
						}
					}
					return
				}
				due()
				other := callservice.NewService(callPresenceOK, cache.NewCallRooms(cs.rdb), mqttc.NewCallNotifier(cs.broker))
				configure(other)
				cs.raceRoomRecovery(t, other, id, a, b, scenario)
			}
			if cs.roomIDForLock(t, a) != "" || cs.roomIDForLock(t, b) != "" || cs.rdb.Exists(ctx, key, key+":answered").Val() != 0 || !errors.Is(cs.rdb.ZScore(ctx, "call:rooms:active", id).Err(), redis.Nil) {
				t.Fatal("room, index or lock retained")
			}
			online(a, true)
			online(b, true)
			for _, pair := range [][2]string{{a, b}, {b, a}} {
				next := request(pair[0], pair[1])
				// Simulate an orphaned index entry for the previous room.
				if err := cs.rdb.ZAdd(ctx, "call:rooms:active", redis.Z{Member: id, Score: -1}).Err(); err != nil {
					t.Fatal(err)
				}
				if batch, err := cache.NewCallRooms(cs.rdb).ReapDue(ctx, 64, p); err != nil || len(batch.Reclaimed) != 0 || cs.roomIDForLock(t, pair[0]) != next {
					t.Fatal("stale reap affected new room", err)
				}
				post(pair[0], "cancel", map[string]any{"room_id": next})
			}
		})
	}
}

func (cs *callSuite) raceRoomRecovery(t *testing.T, other *callservice.Service, id, a, b, scenario string) {
	t.Helper()
	ctx := context.Background()
	var wg sync.WaitGroup
	start := make(chan struct{})
	race := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); <-start; fn() }() }
	race(func() { other.ReapOnce(ctx) })
	race(func() { cs.calls.ReapOnce(ctx) })
	race(func() {
		if _, err := cs.calls.Answer(ctx, id, a, b, false); err != nil && !errors.Is(err, callservice.ErrNotFound) {
			t.Error(err)
		}
	})
	if scenario == "hangup_race" {
		race(func() {
			if _, err := other.End(ctx, id, a, false, "hangup"); err != nil && !errors.Is(err, callservice.ErrNotFound) {
				t.Error(err)
			}
		})
	}
	close(start)
	wg.Wait()
	count := 0
	for _, m := range cs.broker.published {
		if m.Type != "room_cancel" || m.Msg["room_id"] != id {
			continue
		}
		count++
		target := b
		if scenario == "callee_offline" {
			target = a
		}
		validReason := m.Msg["reason"] == "peer_offline" || (scenario == "hangup_race" && m.Msg["reason"] == "hangup")
		if !strings.Contains(m.Topic, "sn_"+target) || !validReason {
			t.Fatalf("unexpected cancellation %+v", m)
		}
	}
	want := 1
	if scenario == "both_offline" {
		want = 0
	}
	if count != want {
		t.Fatalf("got %d cancels, want %d", count, want)
	}
	if scenario != "hangup_race" && cs.calls.Metrics()["call_rooms_reclaimed_total"]+other.Metrics()["call_rooms_reclaimed_total"] != 1 {
		t.Fatal("expected one reclaim")
	}
}

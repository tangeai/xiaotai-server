package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"thing-connect/internal/cache"
	"thing-connect/internal/config"
	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/queuehealth"
	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/voip"
	"thing-connect/voip-server/apiresp"
	"thing-connect/voip-server/wechat"
)

type sharedAuthBroker struct {
	rooms      map[string]int
	publishErr error
}

func (b *sharedAuthBroker) PublishContext(_ context.Context, topic string, _ byte, payload any) error {
	if strings.HasSuffix(topic, "/cmd") {
		envelope := payload.(map[string]any)
		fields := envelope["payload"].(map[string]any)
		b.rooms[fields["wx_room_id"].(string)]++
		return b.publishErr
	}
	return nil
}

func TestSharedDeviceWeChatAuthorization(t *testing.T) {
	ctx := context.Background()
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { _ = db.Close() })
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	const device, app, name = "VOIP-SHARE-QA", "wx-local-voip-share", "小钛测试"
	exec := func(query string, args ...any) int64 {
		t.Helper()
		result, err := db.Exec(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := result.LastInsertId()
		return id
	}
	newUser := func(user string, quota int) int64 {
		id := exec(`INSERT INTO users(email,password,bind_quota) VALUES(?, 'fixture', ?)`, user+"-voip@fixture.test", quota)
		t.Cleanup(func() {
			exec(`DELETE FROM users WHERE id=?`, id)
			_ = rdb.Del(ctx, wxLoginBindingKey(id, app)).Err()
		})
		return id
	}
	owner, first, second, other := newUser("owner", 5), newUser("first", 0), newUser("second", 0), newUser("other", 0)
	exec(`INSERT INTO device_pool(device_id,device_key,status) VALUES(?, 'fixture',1)`, device)
	exec(`INSERT INTO device_bind(device_id,device_name,user_id,last_user_id,bind_time) VALUES(?,?,?,?,NOW())`, device, name, owner, owner)
	exec(`INSERT INTO device_profile(device_id,profile) VALUES(?,?)`, device, `{"voip":{"audio_rate":16000,"audio_channels":1}}`)
	t.Cleanup(func() {
		exec(`DELETE FROM voip_shared_rooms WHERE device_id=?`, device)
		exec(`DELETE FROM voip_device_auth WHERE device_id=?`, device)
		exec(`DELETE FROM device_profile WHERE device_id=?`, device)
		exec(`DELETE FROM device_bind WHERE device_id=?`, device)
		exec(`DELETE FROM device_pool WHERE device_id=?`, device)
	})
	shareService, err := deviceshare.New(mysqlstore.NewDeviceShares(db), redisview.DeviceList{Client: rdb}, deviceshare.Policy{InviteTTLMinutes: 15}, testenv.DiscardWatchRevokes{})
	if err != nil {
		t.Fatal(err)
	}
	claim := func(user int64) int64 {
		t.Helper()
		invite, err := shareService.CreateInvite(ctx, owner, device)
		if err != nil {
			t.Fatal(err)
		}
		id, err := shareService.ClaimInvite(ctx, user, invite.Token)
		if err != nil || id != invite.ID {
			t.Fatalf("claim: id=%d expected=%d error=%v", id, invite.ID, err)
		}
		return id
	}
	a, b := claim(first), claim(second)
	t.Cleanup(func() { exec(`DELETE FROM device_share_invalidations WHERE share_id IN (?,?)`, a, b) })
	if a == b {
		t.Fatal("each guest requires a distinct invitation")
	}

	cfg.Wechat = config.WechatCfg{DefaultAppID: app, Apps: map[string]config.WxApp{app: {Secret: "fixture", ModelID: "model-fixture", Token: "testtoken"}}}
	var duringToken func()
	tokenService := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if duringToken != nil {
			duringToken()
		}
		_, _ = io.WriteString(w, `{"code":0,"data":{"peer_id":"whips://fixture","token":"fixture-token"}}`)
	}))
	t.Cleanup(tokenService.Close)
	cfg.Tirtc.Endpoint, cfg.Tirtc.AccessKeyID, cfg.Tirtc.AppID, cfg.Tirtc.SecretKeyID = tokenService.URL, "fixture", "fixture", "fixture"
	broker := &sharedAuthBroker{rooms: make(map[string]int)}
	s := NewServer(cfg, db, rdb, broker, deviceprofile.NewService(mysqlstore.NewDeviceProfileStore(db)), nil, unusedRefreshGate, mysqlstore.NewVoipAuthorizations(db), mysqlstore.NewVoipSharedRooms(db), cache.NewVoipSharedCallAttempts(rdb))
	s.miniLogin = func(_ context.Context, _, _, code string) (string, error) {
		return code + "-openid", nil
	}
	var beforeDispatch func()
	s.withAccessToken = func(_ context.Context, _, _ string, _ wechat.RefreshGate, f func(string) error) error {
		if beforeDispatch != nil {
			action := beforeDispatch
			beforeDispatch = nil
			action()
		}
		return f("fixture-access-token")
	}
	s.snTicket = func(_ context.Context, _, target, model string) (string, error) {
		if target != device || model != "model-fixture" {
			t.Fatal("ticket addressed to another device or model")
		}
		return "fixture-ticket", nil
	}
	usage := 0
	var direction string
	s.RecordUsage = func(id, kind string) {
		if id != device {
			t.Error("wrong VoIP device")
		}
		direction = kind
		usage++
	}
	var destinations []string
	s.callWechat = func(_ context.Context, _ string, payload map[string]any) error {
		if payload["sn"] != device || payload["model_id"] != "model-fixture" {
			t.Fatal("call targeted a different device or model")
		}
		destinations = append(destinations, payload["openid"].(string))
		return nil
	}
	router := gin.New()
	s.Register(router)
	jwtFor := func(claims jwt.MapClaims) string {
		t.Helper()
		claims["exp"] = time.Now().Add(time.Hour).Unix()
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.JWTSecret))
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	userJWT := func(id int64) string { return jwtFor(jwt.MapClaims{"user_id": id}) }
	devJWT := jwtFor(jwt.MapClaims{"device_id": device})
	request := func(method, endpoint, token string, body map[string]any, expected int) json.RawMessage {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/v1/voip"+endpoint, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		var envelope struct {
			Code int
			Data json.RawMessage
		}
		if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil || envelope.Code != expected {
			t.Fatalf("%s: expected code %d, status %d, got %s, error %v", endpoint, expected, res.Code, res.Body.String(), err)
		}
		return envelope.Data
	}
	ticket := func(user int64, code int) {
		t.Helper()
		request(http.MethodPost, "/user/sn-ticket", userJWT(user), gin.H{"device_id": device}, code)
	}
	login := func(user int64, name string) {
		t.Helper()
		request(http.MethodPost, "/user/wechat-mini-login", userJWT(user), gin.H{"code": name}, 0)
	}
	report := func(user int64, identity string, code int) {
		t.Helper()
		request(http.MethodPost, "/user/report-auth", userJWT(user), gin.H{"device_id": device, "wx_open_id": identity + "-openid", "wx_model_id": "model-fixture", "authorization_created": true, "device_name": name}, code)
	}
	authList := func(user int64, count int) {
		t.Helper()
		var response struct{ List []voip.UserAuthorization }
		data := request(http.MethodGet, "/user/auth-list", userJWT(user), nil, 0)
		if err := json.Unmarshal(data, &response); err != nil || len(response.List) != count {
			t.Fatalf("user authorization list count: %s, error=%v", data, err)
		}
	}
	contacts := func(want ...string) {
		t.Helper()
		data := request(http.MethodGet, "/device/contacts", devJWT, nil, 0)
		var response struct{ Contacts []deviceVoipContact }
		if err := json.Unmarshal(data, &response); err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(response.Contacts))
		for _, c := range response.Contacts {
			got = append(got, c.WxOpenID)
		}
		if len(want) > 0 && (len(got) == 0 || got[0] != want[0]) {
			t.Fatalf("owner should remain first: %v", got)
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("contacts=%v, expected %v", got, want)
		}
	}
	outgoing := func(identity string, code int) string {
		t.Helper()
		want := usage
		if code == 0 {
			want++
		}
		data := request(http.MethodPost, "/device/call", devJWT, gin.H{"device_id": device, "wx_user_openid": identity, "wx_room_type": "voice"}, code)
		if usage != want || (usage > 0 && direction != "outbound") {
			t.Fatalf("outgoing usage=%d want=%d", usage, want)
		}
		if code != 0 {
			return ""
		}
		var call struct {
			ID string `json:"call_id"`
		}
		if err := json.Unmarshal(data, &call); err != nil || call.ID == "" {
			t.Fatalf("call did not return an identifier: %s, error %v", data, err)
		}
		s.ReleaseOutgoingCallGuards(ctx, app, device, identity, call.ID)
		return call.ID
	}
	callback := func(identity, room, callID string, expected error) {
		t.Helper()
		err := s.AuthorizeVoipRoom(ctx, device, identity, app, room, callID, device, true)
		if !errors.Is(err, expected) {
			t.Fatalf("callback room %s error=%v, expected %v", room, err, expected)
		}
	}
	postCallback := func(identity, room, payload string, expected int) string {
		t.Helper()
		t.Cleanup(func() { _ = rdb.Del(ctx, voipNotificationKey(app, room)).Err() })
		xml := fmt.Sprintf(`<xml><MsgType>event</MsgType><Event>iot_voip_notify</Event><Action>join_voip_room</Action><FromUserName>%s</FromUserName><Sn>%s</Sn><RoomId>%s</RoomId><Payload><![CDATA[%s]]></Payload></xml>`, identity, device, room, payload)
		req := httptest.NewRequest(http.MethodPost, "/v1/voip/notification/"+app+"?signature=d4165bffb097ee301b4364296e6a865bd9562417&timestamp=1614900000&nonce=123456", strings.NewReader(xml))
		res := httptest.NewRecorder()
		var logs bytes.Buffer
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
		defer slog.SetDefault(previous)
		router.ServeHTTP(res, req)
		var response struct {
			Code int `json:"errcode"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil || response.Code != expected {
			t.Fatalf("signed callback advertised code %d, expected %d: %s, error=%v", response.Code, expected, res.Body.String(), err)
		}
		output := logs.String()
		for _, secret := range []string{identity, room, payload, device, tokenService.URL, "fixture-token", "fixture-access-token"} {
			if secret != "" && strings.Contains(output, secret) {
				t.Fatal("callback log contains private fixture data")
			}
		}
		return output
	}
	wireCallback := func(identity, room, callID string, expected int, fromMiniProgram ...bool) string {
		t.Helper()
		var payload string
		var err error
		if len(fromMiniProgram) != 0 && fromMiniProgram[0] {
			var miniPayload []byte
			miniPayload, err = json.Marshal(map[string]any{
				"id": callID, "from": identity, "to": device, "room_type": "voice", "device_share_call": true,
			})
			payload = string(miniPayload)
		} else {
			payload, err = wechat.OutgoingCallPayload("", callID, device, identity, "voice", identity != "owner-openid")
		}
		if err != nil {
			t.Fatal(err)
		}
		before := usage
		logs := postCallback(identity, room, payload, expected)
		if len(fromMiniProgram) == 0 && before != usage {
			t.Fatal("counted outgoing callback twice")
		}
		if callID != "" && strings.Contains(logs, callID) {
			t.Fatal("callback log contains the raw ticket")
		}
		return logs
	}
	assertLog := func(logs string, want ...string) {
		t.Helper()
		for _, field := range want {
			if !strings.Contains(logs, field) {
				t.Fatalf("callback log is missing %s: %s", field, logs)
			}
		}
	}
	ticket(other, apiresp.ErrForbidden)
	for _, actor := range []struct {
		user     int64
		identity string
	}{{owner, "owner"}, {first, "first"}, {second, "second"}} {
		ticket(actor.user, 0)
		login(actor.user, actor.identity)
		report(actor.user, actor.identity, 0)
		authList(actor.user, 1)
	}
	report(first, "owner", apiresp.ErrWechatLoginInvalid)
	login(first, "owner")
	report(first, "owner", apiresp.ErrForbidden)
	authList(first, 0)
	login(first, "first")
	contacts("owner-openid", "first-openid", "second-openid")
	miniTicketBody := gin.H{"device_id": device, "wx_app_id": app}
	startMiniCall := func(user int64) string {
		t.Helper()
		var proof struct {
			ID string `json:"call_id"`
		}
		before := usage
		data := request(http.MethodPost, "/user/shared-call-ticket", userJWT(user), miniTicketBody, 0)
		if before != usage {
			t.Fatal("counted ticket")
		}
		if err := json.Unmarshal(data, &proof); err != nil || proof.ID == "" {
			t.Fatalf("missing mini-program call ticket: %s, %v", data, err)
		}
		return proof.ID
	}
	login(other, "other")
	request(http.MethodPost, "/user/shared-call-ticket", userJWT(other), miniTicketBody, apiresp.ErrForbidden)
	// Drop the completion request or its response while retaining real Redis state.
	fault := new(completionFault)
	rdb.AddHook(fault)
	for _, tc := range []struct {
		room       string
		failures   int
		afterWrite bool
		replay     int
	}{
		{"qa-before-write", 1, false, 0}, {"qa-after-write", 1, true, 0}, {"qa-persistent", 2, false, wechat.ErrCodeWxaPushToDeviceFailed}, {"qa-lost-ack", 2, true, 0},
	} {
		key := voipNotificationKey(app, tc.room)
		fault.key, fault.remaining, fault.after = key, tc.failures, tc.afterWrite
		initial := usage
		for i, code := range []int{0, tc.replay} {
			postCallback("owner-openid", tc.room, `{"room_type":"voice"}`, code)
			state, err := rdb.Get(ctx, key).Result()
			ttl := rdb.TTL(ctx, key).Val()
			sending := strings.HasPrefix(state, voipNotificationSending)
			if sending {
				state = "sending"
			}
			t.Logf("room=%s callback=%d state=%s ttl=%v publishes=%d usage=%d code=%d", tc.room, i+1, state, ttl, broker.rooms[tc.room], usage-initial, code)
			if err != nil || fault.remaining != 0 || ttl < 9*time.Minute || broker.rooms[tc.room] != 1 || usage-initial != 1 || sending != (tc.replay != 0) || (!sending && state != "done") {
				t.Fatal("unsafe completion replay", err)
			}
		}
	}
	broker.publishErr = context.DeadlineExceeded
	initial := usage
	for i := 0; i < 2; i++ {
		postCallback("owner-openid", "qa-unknown", `{"room_type":"voice"}`, wechat.ErrCodeWxaPushToDeviceFailed)
	}
	broker.publishErr = nil
	if broker.rooms["qa-unknown"] != 1 || usage != initial || !strings.HasPrefix(rdb.Get(ctx, voipNotificationKey(app, "qa-unknown")).Val(), voipNotificationSending) {
		t.Fatal("uncertain MQTT dispatch replayed")
	}
	beforeMini := usage
	postCallback("owner-openid", "owner-mini-room", `{"room_type":"voice"}`, 0)
	logs := postCallback("second-openid", "malformed-mini-room", "private-unparseable-payload", wechat.ErrCodeWxaUnexpectedAction)
	assertLog(logs, `"stage":"authorize_room"`, `"reason":"missing_share_flag"`, `"wechat_errcode":4`, `"payload_encoding":"raw"`, `"payload_parsed":false`)
	if broker.rooms["owner-mini-room"] != 1 || broker.rooms["malformed-mini-room"] != 0 {
		t.Fatal("owner call should arrive and malformed visitor callback should be rejected")
	}
	miniCall := startMiniCall(second)
	logs = wireCallback("first-openid", "other-mini-room", miniCall, wechat.ErrCodeWxaUnexpectedAction, true)
	assertLog(logs, `"reason":"ticket_unavailable_or_mismatch"`, `"payload_parsed":true`, `"call_id_length":32`)
	wireCallback("second-openid", "mini-room", miniCall, 0, true)
	wireCallback("second-openid", "mini-room", miniCall, 0, true)
	wireCallback("second-openid", "different-mini-room", miniCall, wechat.ErrCodeWxaUnexpectedAction, true)
	if usage != beforeMini+2 || direction != "inbound" {
		t.Fatalf("owner and visitor usage=%d", usage-beforeMini)
	}
	if broker.rooms["mini-room"] != 1 {
		t.Fatalf("mini-program callback published %d joins", broker.rooms["mini-room"])
	}
	cancelMini := gin.H{"device_id": device, "wx_app_id": app, "wx_room_id": "mini-room"}
	request(http.MethodPost, "/user/cancel", userJWT(first), cancelMini, apiresp.ErrForbidden)
	request(http.MethodPost, "/user/cancel", userJWT(second), cancelMini, 0)
	request(http.MethodPost, "/user/cancel", userJWT(second), cancelMini, 0)
	cancelled, err := s.sharedRooms.ClaimRevokedRooms(ctx)
	if err != nil || len(cancelled) != 1 || cancelled[0].RoomID != "mini-room" {
		t.Fatalf("guest cancellation queued the wrong rooms: %+v, %v", cancelled, err)
	}
	request(http.MethodPost, "/device/call-ended", devJWT, gin.H{"wx_app_id": app, "wx_room_id": "mini-room"}, 0)
	lateMiniCall := startMiniCall(first)
	var zeroQuota int
	if err := db.Get(&zeroQuota, "SELECT bind_quota FROM users WHERE id=?", first); err != nil || zeroQuota != 0 {
		t.Fatalf("guest quota changed to %d, error=%v", zeroQuota, err)
	}
	wireCallback("owner-openid", "owner-room", outgoing("owner-openid", 0), 0)
	firstCall := outgoing("first-openid", 0)
	secondCall := outgoing("second-openid", 0)
	wireCallback("first-openid", "first-room", firstCall, 0)
	wireCallback("first-openid", "first-room", firstCall, 0)
	callback("first-openid", "forged-room", secondCall, voip.ErrSharedCallUnavailable)
	wireCallback("second-openid", "second-room", secondCall, 0)
	if broker.rooms["owner-room"] != 1 || broker.rooms["first-room"] != 1 || broker.rooms["second-room"] != 1 {
		t.Fatalf("signed callbacks must publish exactly one join per room, got %v", broker.rooms)
	}
	if !slices.Equal(destinations, []string{"owner-openid", "first-openid", "second-openid"}) {
		t.Fatalf("expected three individually addressed calls, got %v", destinations)
	}
	rooms := mysqlstore.NewVoipSharedRooms(db)
	observe := func(store voip.SharedRoomStore, pending int64, unhealthy bool) int64 {
		t.Helper()
		probe := queuehealth.NewWithMaxAge("voip_share_cancel", store, 2*time.Minute)
		monitorCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go probe.Run(monitorCtx)
		deadline := time.Now().Add(3 * time.Second)
		for {
			values := probe.Metrics()
			if values["voip_share_cancel_backlog_measured_at_ms"] != 0 {
				if values["voip_share_cancel_pending"] != pending || (probe.Health(ctx) != nil) != unhealthy {
					t.Fatalf("unexpected share cancellation health: %v, %v", values, probe.Health(ctx))
				}
				return values["voip_share_cancel_oldest_pending_age_ms"]
			}
			if time.Now().After(deadline) {
				t.Fatal("share cancellation health not sampled")
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	observe(rooms, 0, false)

	beforeDispatch = func() {
		if err := shareService.RevokeShare(ctx, owner, a); err != nil {
			t.Fatal(err)
		}
	}
	outgoing("first-openid", apiresp.ErrVoipAuthInvalid)
	if len(destinations) != 3 {
		t.Fatal("revoked request reached WeChat after getting an access token")
	}
	ticket(first, apiresp.ErrForbidden)
	request(http.MethodPost, "/user/shared-call-ticket", userJWT(first), miniTicketBody, apiresp.ErrForbidden)
	report(first, "first", apiresp.ErrForbidden)
	authList(first, 0)
	wireCallback("first-openid", "late-room", firstCall, wechat.ErrCodeWxaUnexpectedAction)
	logs = wireCallback("first-openid", "late-mini-room", lateMiniCall, wechat.ErrCodeWxaUnexpectedAction, true)
	assertLog(logs, `"stage":"authorize_room"`, `"reason":"no_active_contact"`)
	contacts("owner-openid", "second-openid")
	var invalidationAge int
	if err := db.Get(&invalidationAge, `SELECT TIMESTAMPDIFF(SECOND,invalidated_at,CURRENT_TIMESTAMP(6))
		FROM device_share_invalidations WHERE share_id=?`, a); err != nil || invalidationAge < 0 || invalidationAge > 5 {
		t.Fatalf("revoke did not persist its start time: %d, %v", invalidationAge, err)
	}
	exec(`UPDATE device_share_invalidations SET invalidated_at=CURRENT_TIMESTAMP(6)-INTERVAL 125 SECOND WHERE share_id=?`, a)
	exec(`UPDATE voip_shared_rooms SET next_cancel_at=CURRENT_TIMESTAMP(6)+INTERVAL 30 SECOND WHERE room_id='first-room' AND wx_app_id=?`, app)
	oldAge := observe(rooms, 1, true)
	if delayed, err := rooms.ClaimRevokedRooms(ctx); err != nil || len(delayed) != 0 {
		t.Fatalf("room with a future retry should still count but must not be dispatched: %+v, %v", delayed, err)
	}
	exec(`UPDATE voip_shared_rooms SET next_cancel_at=CURRENT_TIMESTAMP(6) WHERE room_id='first-room' AND wx_app_id=?`, app)
	revoked, err := rooms.ClaimRevokedRooms(ctx)
	if err != nil || len(revoked) != 1 || revoked[0].RoomID != "first-room" {
		t.Fatalf("recovery must cancel only the revoked room: %+v, %v", revoked, err)
	}
	ack := func(token, room string) {
		request(http.MethodPost, "/device/call-ended", token, gin.H{"wx_app_id": app, "wx_room_id": room}, 0)
	}
	ack(jwtFor(jwt.MapClaims{"device_id": "another-device"}), "first-room")
	status, err := rooms.Backlog(ctx)
	if err != nil || status.Pending != 1 {
		t.Fatalf("unconfirmed cancellation disappeared: %+v, %v", status, err)
	}
	exec(`UPDATE voip_shared_rooms SET next_cancel_at=CURRENT_TIMESTAMP(6) WHERE room_id='first-room' AND wx_app_id=?`, app)
	recovered, err := mysqlstore.NewVoipSharedRooms(db).ClaimRevokedRooms(ctx)
	if err != nil || len(recovered) != 1 || recovered[0] != revoked[0] {
		t.Fatalf("restart lost unacknowledged cancellation: %+v, %v", recovered, err)
	}
	if age := observe(mysqlstore.NewVoipSharedRooms(db), 1, true); age < oldAge {
		t.Fatalf("worker retry or restart reset the wait from %d to %d", oldAge, age)
	}
	ack(devJWT, "first-room")
	ack(devJWT, "first-room")
	status, err = rooms.Backlog(ctx)
	if err != nil || status.Pending != 0 {
		t.Fatalf("valid device acknowledgement did not clear backlog: %+v, %v", status, err)
	}
	observe(rooms, 0, false)
	if claim(first) == a {
		t.Fatal("a new invitation reused a revoked share ID")
	}
	contacts("owner-openid", "second-openid")
	report(first, "first", 0)
	callback("first-openid", "old-attempt-room", firstCall, voip.ErrSharedCallUnavailable)
	secondRacingCall := outgoing("second-openid", 0)
	var leaveResult error
	duringToken = func() { leaveResult = shareService.LeaveShare(ctx, second, b) }
	logs = wireCallback("second-openid", "second-race", secondRacingCall, wechat.ErrCodeWxaUnexpectedAction)
	assertLog(logs, `"stage":"recheck_room"`, `"reason":"no_active_contact"`)
	duringToken = nil
	if leaveResult != nil || broker.rooms["second-race"] != 0 {
		t.Fatalf("guest leave during token mint must prevent join: %v, %v", leaveResult, broker.rooms)
	}
	if err := db.Get(&invalidationAge, `SELECT TIMESTAMPDIFF(SECOND,invalidated_at,CURRENT_TIMESTAMP(6))
		FROM device_share_invalidations WHERE share_id=?`, b); err != nil || invalidationAge < 0 || invalidationAge > 5 {
		t.Fatalf("leave did not persist its start time: %d, %v", invalidationAge, err)
	}
	observe(rooms, 2, false)
	outgoing("second-openid", apiresp.ErrVoipAuthInvalid)
	callback("second-openid", "late-second", secondCall, voip.ErrSharedCallUnavailable)
	contacts("owner-openid", "first-openid")
	outgoing("owner-openid", 0)
	outgoing("first-openid", 0)
	revoked, err = rooms.ClaimRevokedRooms(ctx)
	if err != nil || len(revoked) != 2 ||
		!slices.ContainsFunc(revoked, func(r voip.SharedRoom) bool { return r.RoomID == "second-room" }) ||
		!slices.ContainsFunc(revoked, func(r voip.SharedRoom) bool { return r.RoomID == "second-race" }) {
		t.Fatalf("leaving share must cancel the second guest only: %+v, %v", revoked, err)
	}
	firstNewCall := outgoing("first-openid", 0)
	wireCallback("first-openid", "first-new-room", firstNewCall, 0)
	request(http.MethodPost, "/user/delete-auth", userJWT(first), gin.H{"device_id": device, "wx_open_id": "first-openid"}, 0)
	report(first, "first", 0)
	wireCallback("first-openid", "first-old-auth", firstNewCall, wechat.ErrCodeWxaUnexpectedAction)
	cancelled, err = rooms.ClaimRevokedRooms(ctx)
	if err != nil || !slices.ContainsFunc(cancelled, func(r voip.SharedRoom) bool { return r.RoomID == "first-new-room" }) {
		t.Fatalf("reauthorization must not restore a cancelled session: %+v, %v", cancelled, err)
	}
	wechatCall := outgoing("first-openid", 0)
	wireCallback("first-openid", "wechat-invalid-room", wechatCall, 0)
	s.callWechat = func(context.Context, string, map[string]any) error {
		return &wechat.APIError{Errcode: 9}
	}
	outgoing("first-openid", apiresp.ErrVoipAuthInvalid)
	var cancelledByWeChat bool
	if err := db.Get(&cancelledByWeChat, `SELECT cancel_pending_since IS NOT NULL
		FROM voip_shared_rooms WHERE wx_app_id=? AND room_id='wechat-invalid-room'`, app); err != nil || !cancelledByWeChat {
		t.Fatalf("WeChat authorization invalidation did not persist a cancellation time: %v, %v", cancelledByWeChat, err)
	}
	report(first, "first", 0)
	cancelled, err = rooms.ClaimRevokedRooms(ctx)
	if err != nil || !slices.ContainsFunc(cancelled, func(r voip.SharedRoom) bool { return r.RoomID == "wechat-invalid-room" }) {
		t.Fatalf("reauthorization lost the previously invalidated room: %+v, %v", cancelled, err)
	}
}

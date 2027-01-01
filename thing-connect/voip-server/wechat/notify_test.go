package wechat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"thing-connect/internal/deviceprofile"
	"thing-connect/voip-server/tirtcapi"

	"github.com/gin-gonic/gin"
)

// ─── checkSignature ───────────────────────────────────────────────────────────

func TestCheckSignature_Valid(t *testing.T) {
	// 微信文档示例：token=testtoken, timestamp=1614900000, nonce=123456
	// 排序后拼接: 123456 + 1614900000 + testtoken → sha1
	// 预先通过 Python 计算得到的值
	// sorted: "123456", "1614900000", "testtoken" → concat → sha1
	got := checkSignature("d4165bffb097ee301b4364296e6a865bd9562417", "testtoken", "1614900000", "123456")
	if !got {
		t.Error("want true, got false")
	}
}

func TestCheckSignature_InvalidToken(t *testing.T) {
	if checkSignature("anysig", "", "ts", "nonce") {
		t.Error("empty token should return false")
	}
}

func TestCheckSignature_WrongSig(t *testing.T) {
	if checkSignature("badhash", "token", "ts", "nonce") {
		t.Error("wrong signature should return false")
	}
}

func TestCheckSignature_CaseInsensitive(t *testing.T) {
	// sha1 hex 大写也应通过
	got := checkSignature("D4165BFFB097EE301B4364296E6A865BD9562417", "testtoken", "1614900000", "123456")
	if !got {
		t.Error("uppercase hex should still match")
	}
}

// ─── parsePayload ─────────────────────────────────────────────────────────────

func TestParsePayload_Empty(t *testing.T) {
	m := &voipMessage{}
	if err := parsePayload(m); err != nil {
		t.Errorf("empty payload should be no-op, got %v", err)
	}
	if m.PayloadData != nil {
		t.Error("PayloadData should be nil for empty payload")
	}
}

func TestParsePayload_PlainJSON(t *testing.T) {
	m := &voipMessage{
		Payload: `{"id":"call123","from":"device456","to":"openid123","room_type":"video"}`,
	}
	if err := parsePayload(m); err != nil {
		t.Fatalf("plain JSON should parse, got %v", err)
	}
	if m.PayloadData == nil {
		t.Fatal("PayloadData should not be nil")
	}
	if m.PayloadData.ID != "call123" ||
		m.PayloadData.From != "device456" ||
		m.PayloadData.To != "openid123" ||
		m.PayloadData.RoomType != "video" {
		t.Errorf("unexpected payload: %+v", m.PayloadData)
	}
}

func TestParsePayload_Base64JSON(t *testing.T) {
	raw := `{"id":"call789","from":"devXYZ"}`
	encoded := base64.StdEncoding.EncodeToString([]byte(raw))
	m := &voipMessage{Payload: encoded}
	if err := parsePayload(m); err != nil {
		t.Fatalf("base64 JSON should parse, got %v", err)
	}
	if m.PayloadData.ID != "call789" {
		t.Errorf("want id=call789, got %s", m.PayloadData.ID)
	}
}

func TestParsePayload_InvalidJSON(t *testing.T) {
	m := &voipMessage{Payload: "notjson"}
	if err := parsePayload(m); err != nil {
		t.Fatalf("developer-defined payload should be accepted, got %v", err)
	}
	if m.PayloadData != nil {
		t.Fatalf("invalid correlation JSON should leave PayloadData nil, got %+v", m.PayloadData)
	}
}

// ─── wxDecryptMsg ─────────────────────────────────────────────────────────────

func TestWxDecryptMsg_BadKeyLength(t *testing.T) {
	_, _, err := wxDecryptMsg("appid", "cipher", "tooshort")
	if err == nil {
		t.Error("want error for short encodingAESKey")
	}
}

func TestWxDecryptMsg_InvalidBase64Cipher(t *testing.T) {
	// valid 43-char key
	key := "abcdefghijklmnopqrstuvwxyz1234567890ABCDEFG"
	_, _, err := wxDecryptMsg("appid", "not-valid-base64!!!", key)
	if err == nil {
		t.Error("want error for invalid base64 cipher")
	}
}

// --- stubs for pushJoinToDevice test ---

type stubProfiler struct {
	profile string
	remark  string
}

type offlineProfiler struct {
	stubProfiler
}

func (offlineProfiler) IsDeviceOnline(_ context.Context, _ string) bool {
	return false
}

func (s stubProfiler) GetDeviceProfile(_ context.Context, _ string) (string, error) {
	return s.profile, nil
}

func (s stubProfiler) GetDeviceVoipContactRemark(
	_ context.Context, _, _, _ string,
) (string, error) {
	return s.remark, nil
}

type stubPublisher struct {
	called  bool
	count   int
	payload any
}

func (s *stubPublisher) PublishContext(_ context.Context, _ string, _ byte, payload any) error {
	s.called = true
	s.count++
	s.payload = payload
	return nil
}

type notificationProfiler struct {
	stubProfiler
	state           string
	releases, usage int
	failComplete    bool
}

func (p *notificationProfiler) AcquireVoipNotification(_ context.Context, _, _, _ string) (bool, error) {
	if p.state != "" {
		return false, nil
	}
	p.state = "processing"
	return true, nil
}

func (p *notificationProfiler) IsVoipNotificationComplete(_ context.Context, _, _ string) (bool, error) {
	return p.state == "complete", nil
}

func (p *notificationProfiler) CompleteVoipNotification(_ context.Context, _, _, _ string) error {
	if p.failComplete {
		return context.DeadlineExceeded
	}
	p.state = "complete"
	return nil
}

func (p *notificationProfiler) ReleaseVoipNotification(_ context.Context, _, _, _ string, _ bool) {
	p.releases++
	p.state = ""
}

func (p *notificationProfiler) BeginVoipPublish(context.Context, string, string, string) error {
	p.state = "sending"
	return nil
}
func (p *notificationProfiler) RecordIncomingCall(string) { p.usage++ }

func TestHandleNotificationRoomTypeAndRetry(t *testing.T) {
	tests := []struct {
		name              string
		payload           string
		roomType          string
		retry             bool
		completionFailure bool
	}{
		{name: "older payload without room type", payload: `{"id":"fixture-call"}`, roomType: "voice"},
		{name: "older mini program nonce only", payload: "2026120501234-abcdef", roomType: "voice"},
		{name: "completion unavailable", payload: `{"room_type":"voice"}`, roomType: "voice", completionFailure: true},
		{name: "explicit voice", payload: `{"room_type":"voice"}`, roomType: "voice"},
		{name: "video retries after device reports a codec", payload: `{"room_type":"video"}`, roomType: "video", retry: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := make(chan map[string]json.RawMessage, 3)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					http.Error(w, "invalid token request", http.StatusBadRequest)
					return
				}
				requests <- request
				_, _ = io.WriteString(w, `{"code":0,"data":{"peer_id":"whips://fixture","token":"fixture-token"}}`)
			}))
			defer srv.Close()

			message, err := xml.Marshal(voipMessage{
				MsgType: "event", Event: "iot_voip_notify", Action: "join_voip_room",
				RoomID: "fixture-room", Sn: "fixture-device", Payload: tt.payload,
			})
			if err != nil {
				t.Fatal(err)
			}
			prof := &notificationProfiler{stubProfiler: stubProfiler{profile: `{"down_video_mt":"none","audio_rate":8000,"audio_channels":1}`}}
			var publisher stubPublisher
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"errcode":987}`) }))
			defer proxy.Close()
			endpoint := proxy.URL
			router := gin.New()
			router.POST("/notification", func(c *gin.Context) {
				HandleNotification(c, "fixture-app",
					WxAppCfg{ModelID: "fixture-model", Token: "testtoken"},
					TirtcServerCfg{BaseURL: srv.URL, AccessID: "id", AppID: "app", SecretKey: "secret"},
					&publisher, prof, func(string) string { return endpoint })
			})
			post := func(wantCode int) {
				t.Helper()
				request := httptest.NewRequest(http.MethodPost,
					"/notification?signature=d4165bffb097ee301b4364296e6a865bd9562417&timestamp=1614900000&nonce=123456",
					bytes.NewReader(message))
				response := httptest.NewRecorder()
				router.ServeHTTP(response, request)
				var result struct {
					Code int `json:"errcode"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusOK || result.Code != wantCode {
					t.Fatalf("callback status=%d body=%s, want HTTP 200 and errcode %d", response.Code, response.Body, wantCode)
				}
			}

			post(987)
			if prof.usage != 0 || publisher.called || prof.state != "" {
				t.Fatal("proxy callback entered local dispatch")
			}
			endpoint = ""
			if tt.retry {
				post(ErrCodeWxaPushToDeviceFailed)
				if publisher.called || len(requests) != 0 || prof.state != "" {
					t.Fatal("unsupported video should release the callback reservation without requesting a token or notifying the device")
				}
				prof.profile = `{"down_video_mt":"mjpeg","audio_rate":8000,"audio_channels":1}`
			}
			before := prof.releases
			prof.failComplete = tt.completionFailure
			post(0)
			if prof.usage != 1 || prof.releases != before || publisher.count != 1 {
				t.Fatal("first success lost or released")
			}
			if prof.failComplete {
				post(ErrCodeWxaPushToDeviceFailed)
				if prof.usage != 1 || prof.releases != before || publisher.count != 1 {
					t.Fatal("replayed after uncertain completion")
				}
				return
			}
			post(0)
			if publisher.count != 1 || len(requests) != 1 || prof.state != "complete" {
				t.Fatalf("completed callback retry produced tokens=%d notifications=%d state=%q", len(requests), publisher.count, prof.state)
			}
			var noVideo bool
			if err := json.Unmarshal((<-requests)["no_video"], &noVideo); err != nil || noVideo != (tt.roomType == "voice") {
				t.Fatalf("token request no_video=%t, err=%v, room type=%s", noVideo, err, tt.roomType)
			}
			push := publisher.payload.(map[string]any)["payload"].(map[string]any)
			if got := push["wx_room_type"]; got != tt.roomType {
				t.Fatalf("incoming call room type = %v, want %s", got, tt.roomType)
			}
		})
	}
}

func TestPushJoinToDevice_RejectsKnownOfflineDevice(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	var pub stubPublisher
	prof := offlineProfiler{stubProfiler{profile: `{}`}}

	err := pushJoinToDevice(
		c,
		WxAppCfg{ModelID: "model"},
		TirtcServerCfg{
			BaseURL:   "https://tirtc.invalid",
			AccessID:  "id",
			AppID:     "app",
			SecretKey: "secret",
		},
		"wxapp",
		"offline-device",
		&voipMessage{},
		&pub,
		&prof,
	)
	if err == nil || err.Error() != "device offline-device is offline" {
		t.Fatalf("unexpected offline result: %v", err)
	}
	if pub.called {
		t.Fatal("offline call should not publish MQTT")
	}
}

func TestBuildVoipRotationTrace_UsesFinalTokenBodyAndCallDirection(t *testing.T) {
	tests := []struct {
		name      string
		deviceID  string
		message   *voipMessage
		direction string
	}{
		{
			name:      "mini program calls device",
			deviceID:  "dev1",
			message:   &voipMessage{},
			direction: "mini-program-to-device",
		},
		{
			name:     "device calls mini program",
			deviceID: "dev1",
			message: &voipMessage{PayloadData: &voipCallPayload{
				From: "dev1",
			}},
			direction: "device-to-mini-program",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trace, err := buildVoipRotationTrace(tt.deviceID, tt.message, tirtcapi.TokenWxvoipRequest{
				Profile: json.RawMessage(`{
					"down_video_rotation": 1,
					"down_video_mt": "mjpeg",
					"video_res_mode": "fit_screen"
				}`),
			})
			if err != nil {
				t.Fatalf("buildVoipRotationTrace: %v", err)
			}
			if trace.Direction != tt.direction {
				t.Errorf("direction=%q, want %q", trace.Direction, tt.direction)
			}
			if trace.DownVideoRotation != "1" {
				t.Errorf("down_video_rotation=%q, want 1", trace.DownVideoRotation)
			}
			if trace.DownVideoMT != "mjpeg" || trace.VideoResMode != "fit_screen" {
				t.Errorf("unexpected media trace: %+v", trace)
			}
		})
	}
}

func TestPushJoinToDevice_UsesRoomTypeForNoVideo(t *testing.T) {
	tests := []struct {
		name    string
		profile string
		payload string
		want    string
		wantErr error
	}{
		{"voice call from device with video", `{"up_video_mt":"h264","no_video":false,"audio_rate":8000,"audio_channels":1}`, `{"id":"call-1","from":"dev1","room_type":"voice"}`, "true", nil},
		{"video call with uplink only", `{"up_video_mt":"h264","no_video":true,"audio_rate":16000,"audio_channels":2}`, `{"nonce":"call-2","room_type":"video"}`, "false", nil},
		{"video call with downlink only", `{"up_video_mt":"none","down_video_mt":"mjpeg","audio_rate":8000,"audio_channels":1}`, `{"room_type":"video"}`, "false", nil},
		{"video call without reported codecs", `{"no_video":false}`, `{"room_type":"video"}`, "", deviceprofile.ErrVoIPVideoUnsupported},
		{"video call without supported codecs", `{"up_video_mt":"none","down_video_mt":"invalid"}`, `{"room_type":"video"}`, "", deviceprofile.ErrVoIPVideoUnsupported},
		{"legacy opaque payload without type", `{"no_video":false,"audio_rate":8000,"audio_channels":1}`, "opaque-payload", "true", nil},
		{"unknown room type", `{"up_video_mt":"h264","audio_rate":8000,"audio_channels":1}`, `{"room_type":"unknown"}`, "true", nil},
		{"missing room type", `{"audio_rate":16000,"audio_channels":1}`, "", "true", nil},
		{"unsupported audio rate", `{"audio_rate":48000,"audio_channels":1}`, `{"room_type":"voice"}`, "", tirtcapi.ErrMediaProfile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := make(chan map[string]json.RawMessage, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					http.Error(w, "invalid token request", http.StatusBadRequest)
					return
				}
				requests <- body
				_, _ = io.WriteString(w, `{"code":0,"data":{"peer_id":"whips://x","token":"tok"}}`)
			}))
			defer srv.Close()

			msg := &voipMessage{Payload: base64.StdEncoding.EncodeToString([]byte(tt.payload))}
			if err := parsePayload(msg); err != nil {
				t.Fatal(err)
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			cfg := TirtcServerCfg{BaseURL: srv.URL, AccessID: "id", AppID: "app", SecretKey: "secret"}
			var publisher stubPublisher
			err := pushJoinToDevice(c, WxAppCfg{ModelID: "model"}, cfg, "wxapp", "dev1", msg, &publisher, stubProfiler{profile: tt.profile})
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) || len(requests) != 0 || publisher.called {
					t.Fatalf("invalid call proceeded: err=%v requests=%d published=%t", err, len(requests), publisher.called)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := string((<-requests)["no_video"]); got != tt.want {
				t.Errorf("token request no_video = %q, want %q", got, tt.want)
			}
			roomType := "voice"
			if tt.want == "false" {
				roomType = "video"
			}
			if !publisher.called {
				t.Fatal("expected an incoming call to be published")
			}
			push := publisher.payload.(map[string]any)["payload"].(map[string]any)
			if got := push["wx_room_type"]; got != roomType {
				t.Errorf("incoming call room type = %v, want %s", got, roomType)
			}
		})
	}
}

// TestPushJoinToDevice_ForwardsProfileFields verifies that TiRTC profile
// fields are merged without a fixed Go field list. Local mini-program UI
// fields are filtered and call-scoped values remain server-owned.
func TestPushJoinToDevice_ForwardsProfileFields(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"peer_id":"whips://x","token":"tok"}}`))
	}))
	defer srv.Close()

	prof := stubProfiler{
		profile: `{"screen_width":640,"screen_height":480,"camera_rotation":90,"down_video_rotation":1,"object_fit":"contain","audio_rate":8000,"audio_channels":1,"video_mt":"h264","up_video_mt":"h264","down_video_mt":"mjpeg","down_audio_mt":"amr","video_res_mode":"fit_screen","future_media_option":{"enabled":true},"device_id":"untrusted","wx_payload":"untrusted","calling_timeout_sec":30}`,
		remark:  "客厅联系人",
	}
	var pub stubPublisher

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	tirtcCfg := TirtcServerCfg{BaseURL: srv.URL, AccessID: "id", AppID: "app", SecretKey: "secret"}
	appCfg := WxAppCfg{ModelID: "model"}
	msg := &voipMessage{
		SessionKey:  "sk",
		RoomID:      "room",
		ServerToken: "st",
		OpenID:      "openid",
		Payload:     "server-payload",
		PayloadData: &voipCallPayload{
			ID:       "call-1",
			From:     "dev1",
			RoomType: "video",
		},
	}

	if err := pushJoinToDevice(c, appCfg, tirtcCfg, "wxapp", "dev1", msg, &pub, &prof); err != nil {
		t.Fatalf("pushJoinToDevice: %v", err)
	}
	if !pub.called {
		t.Fatal("publisher.Publish was not called")
	}
	envelope, ok := pub.payload.(map[string]any)
	if !ok {
		t.Fatalf("published payload type=%T, want map[string]any", pub.payload)
	}
	push, ok := envelope["payload"].(map[string]any)
	if !ok {
		t.Fatalf("published envelope payload=%T, want map[string]any", envelope["payload"])
	}
	if push["wx_user_remark"] != "客厅联系人" || push["wx_user_nickname"] != "客厅联系人" {
		t.Fatalf("incoming caller remark not forwarded: %+v", push)
	}
	if push["wx_call_id"] != "call-1" ||
		push["wx_from"] != "dev1" ||
		push["wx_room_type"] != "video" {
		t.Fatalf("outgoing correlation fields not forwarded: %+v", push)
	}
	for key, want := range map[string]any{
		"wx_session_key":      "sk",
		"wx_room_id":          "room",
		"wx_session_token":    "st",
		"wx_app_id":           "wxapp",
		"device_id":           "dev1",
		"wx_payload":          "server-payload",
		"wx_model_id":         "model",
		"video_res_mode":      "fit_screen",
		"down_video_rotation": float64(1),
	} {
		if got := gotBody[key]; got != want {
			t.Errorf("token request %s=%v, want %v", key, got, want)
		}
	}
	if option, ok := gotBody["future_media_option"].(map[string]any); !ok || option["enabled"] != true {
		t.Errorf("future profile field not forwarded: %v", gotBody["future_media_option"])
	}
	for _, key := range []string{"camera_rotation", "object_fit"} {
		if _, ok := gotBody[key]; ok {
			t.Errorf("local UI field %s must not be sent to token API", key)
		}
	}

	if gotBody["up_video_mt"] != "h264" {
		t.Errorf("up_video_mt not forwarded: want h264, got %v", gotBody["up_video_mt"])
	}
	if gotBody["down_video_mt"] != "mjpeg" {
		t.Errorf("down_video_mt not forwarded: want mjpeg, got %v", gotBody["down_video_mt"])
	}
	if gotBody["down_audio_mt"] != "amr" {
		t.Errorf("down_audio_mt not forwarded: want amr, got %v", gotBody["down_audio_mt"])
	}
	if _, ok := gotBody["video_mt"]; ok {
		t.Errorf("legacy video_mt must be omitted when directional fields are set: %v", gotBody["video_mt"])
	}
}

// TestPushJoinToDevice_LegacyVideoMt verifies the backward-compat path: when
// only the legacy video_mt field is in the device profile (no up_video_mt /
// down_video_mt), it is forwarded as video_mt to the token API.
func TestPushJoinToDevice_LegacyVideoMt(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"peer_id":"whips://x","token":"tok"}}`))
	}))
	defer srv.Close()

	prof := stubProfiler{profile: `{"screen_width":1,"screen_height":1,"audio_rate":8000,"audio_channels":1,"video_mt":"h264","calling_timeout_sec":30}`}
	var pub stubPublisher

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	tirtcCfg := TirtcServerCfg{BaseURL: srv.URL, AccessID: "id", AppID: "app", SecretKey: "secret"}
	appCfg := WxAppCfg{ModelID: "model"}
	msg := &voipMessage{SessionKey: "sk", RoomID: "room", ServerToken: "st", OpenID: "openid", PayloadData: &voipCallPayload{RoomType: "video"}}

	if err := pushJoinToDevice(c, appCfg, tirtcCfg, "wxapp", "dev2", msg, &pub, &prof); err != nil {
		t.Fatalf("pushJoinToDevice: %v", err)
	}
	if !pub.called {
		t.Fatal("publisher.Publish was not called")
	}

	if gotBody["video_mt"] != "h264" {
		t.Errorf("legacy video_mt not forwarded: want h264, got %v", gotBody["video_mt"])
	}
	if _, ok := gotBody["up_video_mt"]; ok {
		t.Errorf("up_video_mt should not be sent in legacy path, got %v", gotBody["up_video_mt"])
	}
	if _, ok := gotBody["down_video_mt"]; ok {
		t.Errorf("down_video_mt should not be sent in legacy path, got %v", gotBody["down_video_mt"])
	}
}

type joinPublishFunc func(context.Context, string, byte, any) error

func (f joinPublishFunc) PublishContext(ctx context.Context, topic string, qos byte, msg any) error {
	return f(ctx, topic, qos, msg)
}

func TestPushJoinToDevicePublishesWithRequestDeadlineAndCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"code":0,"data":{"peer_id":"whips://x","token":"tok"}}`)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	requestDeadline, _ := ctx.Deadline()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx)
	cfg := TirtcServerCfg{BaseURL: srv.URL, AccessID: "id", AppID: "app", SecretKey: "secret"}
	msg := &voipMessage{SessionKey: "sk", RoomID: "room", ServerToken: "st", OpenID: "openid"}
	prof := stubProfiler{profile: `{"audio_rate":16000,"audio_channels":1}`}
	pub := joinPublishFunc(func(got context.Context, topic string, qos byte, _ any) error {
		deadline, ok := got.Deadline()
		if !ok || !deadline.Equal(requestDeadline) || topic != "device/sn_dev/cmd" || qos != 1 {
			t.Fatalf("unexpected publish deadline or topic: deadline=%v topic=%q qos=%d", deadline, topic, qos)
		}
		cancel()
		return got.Err()
	})
	if err := pushJoinToDevice(c, WxAppCfg{ModelID: "model"}, cfg, "wxapp", "dev", msg, pub, prof); !errors.Is(err, context.Canceled) {
		t.Fatalf("pushJoinToDevice = %v, want context.Canceled", err)
	}
}

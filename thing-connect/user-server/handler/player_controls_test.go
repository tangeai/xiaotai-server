package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/devicewatch"
	"thing-connect/internal/playercontrols"
	"thing-connect/internal/service"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/userauth"
)

func TestControlsRequestDecode(t *testing.T) {
	for _, body := range []string{
		"", "null", "[]", "{}", "{1:2}", `{"reset":true}`, `{"device_id":"a"`,
		`{"device_id":"a","controls":`, `{"device_id":"a","reset":true}{}`,
		`{"device_id":"a","reset":false}`, `{"device_id":"a","reset":null}`,
		`{"device_id":"a","reset":1}`, `{"device_id":"a","foo":true}`,
		`{"device_id":"a","Reset":true}`, `{"device_id":"a","Controls":{}}`,
		`{"Device_id":"a","reset":true}`, `{"device_id":"a","device_id":"b"}`,
		`{"device_id":"a","reset":true,"r\u0065set":true}`,
		`{"device_id":"a","controls":{},"controls":{}}`,
		`{"device_id":1}`, `{"device_id":null}`, `{"device_id":"　 "}`,
		`{"device_id":"` + strings.Repeat("a", 65) + `"}`,
		`{"device_id":"a\nb"}`, `{"device_id":"\na"}`, `{"device_id":"a\n"}`,
		`{"device_id":"\ta"}`, `{"device_id":"a\t"}`,
		"{\"device_id\":\"a\xff\"}",
	} {
		if new(controlsRequest).decode(strings.NewReader(body)) {
			t.Errorf("accepted %q", body)
		}
	}
	if new(controlsRequest).decode(http.MaxBytesReader(nil, io.NopCloser(strings.NewReader(`{"device_id":"a","reset":true}`)), 8)) {
		t.Fatal("accepted oversized request")
	}
	var reset, save controlsRequest
	if !reset.decode(strings.NewReader(`{"device_id":"　 a 　","reset":true}`)) || reset.device != "a" || !reset.reset || reset.controls != nil {
		t.Fatal(reset)
	}
	id := strings.Repeat("a", 64)
	if !save.decode(strings.NewReader(`{"controls":{"center":{}},"device_id":" `+id+` "}`)) || save.device != id || save.reset || string(save.controls) != `{"center":{}}` {
		t.Fatal(save)
	}
}

func TestControlsRequireLogin(t *testing.T) {
	r := gin.New()
	RegisterPlayerControls(r, userauth.Middleware("fixture"), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("PUT", "/v1/user/device/player-controls", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}

type watchPresence struct{}

func (watchPresence) DeviceOnline(context.Context, []string) (map[string]bool, error) {
	return map[string]bool{"controls125": true}, nil
}

func TestPlayerControlsLifecycle(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	add := func(email string) int64 {
		res := db.MustExec("INSERT INTO users(email,password) VALUES(?,'fixture')", email)
		id, _ := res.LastInsertId()
		return id
	}
	owner, guest := add("owner125@fixture.test"), add("guest125@fixture.test")
	defer db.Exec("DELETE FROM users WHERE id IN (?,?)", owner, guest)
	for _, table := range []string{"device_pool", "device_bind", "device_profile", "device_player_controls", "device_shares"} {
		defer db.Exec("DELETE FROM " + table + " WHERE device_id='controls125'")
	}
	db.MustExec("INSERT INTO device_pool(device_id,device_key,status) VALUES('controls125','fixture',1)")
	db.MustExec("INSERT INTO device_bind(device_id,device_name,user_id,last_user_id,bind_time) VALUES('controls125','fixture',?,?,NOW())", owner, owner)
	db.MustExec(`INSERT INTO device_profile(device_id,profile) VALUES('controls125','{"call":{"connection_proof_v1":true,"future":1},"private":{"audio_rate":8000},"stream":{"future":1,"up_video_streamid":6,"controls":{"center":{"label":"启动"}}}}')`)
	profile := deviceprofile.NewService(mysql.NewDeviceProfileStore(db))
	controls := playercontrols.New(mysql.NewPlayerControls(db), profile)
	r := gin.New()
	user := owner
	auth := func(c *gin.Context) { c.Set("user_id", user) }
	RegisterPlayerControls(r, auth, controls)
	defer SetTirtcCredentials(tirtcAppID, tirtcAccessKeyID, tirtcSecretKeyID, tirtcEndpoint)
	SetTirtcCredentials("app", "fixture", "fixture", "fixture")
	bind := service.NewBindService(mysql.NewBindStore(db), mysql.NewCacheStore(rdb), nil, struct{ service.BindAttempts }{}, service.ServiceConfig{}, testenv.DiscardWatchRevokes{})
	RegisterDeviceWatch(r, auth, devicewatch.New(mysql.NewDeviceWatch(db)), bind, profile, controls)
	r.GET("/v1/user/device/rtc-token", auth, (&Server{bindSvc: bind}).getRtcToken)
	shares, err := deviceshare.New(mysql.NewDeviceShares(db), watchPresence{}, deviceshare.Policy{InviteTTLMinutes: 15}, testenv.DiscardWatchRevokes{})
	if err != nil {
		t.Fatal(err)
	}
	RegisterDeviceShares(r, auth, shares)
	request := func(body string, status, code int) playercontrols.View {
		t.Helper()
		method, path := "PUT", "player-controls"
		if body == "" {
			method, path, body = "POST", "watch", `{"device_id":"controls125"}`
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, "/v1/user/device/"+path, strings.NewReader(body)))
		var result struct {
			Code int
			Data struct {
				playercontrols.View
				Profiles map[string]map[string]json.RawMessage `json:"profiles"`
				Watch    playercontrols.View                   `json:"player_controls"`
			}
		}
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Code != status || result.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d code %d", w.Code, result.Code)
		}
		if method == "POST" {
			if status == 200 {
				checkWatchResponse(t, w.Body.Bytes())
				profiles := result.Data.Profiles
				if len(profiles) != 2 || string(profiles["call"]["connection_proof_v1"]) != "true" || string(profiles["stream"]["up_video_streamid"]) != "6" || profiles["stream"]["future"] != nil {
					t.Fatal("invalid watch projection")
				}
			} else if status == 403 && !strings.Contains(w.Body.String(), "当前账号无权查看该设备") {
				t.Fatal("wrong watch denial")
			}
			return result.Data.Watch
		}
		return result.Data.View
	}
	const reset = `{"device_id":"controls125","reset":true}`
	checkCollapsed := func(body string, effective, device, overridden bool) {
		t.Helper()
		v := request(body, 200, 200)
		if !v.CanEdit || v.HasOverride != overridden || v.DeviceDefault == nil ||
			v.Effective.Collapsed != effective || v.DeviceDefault.Collapsed != device {
			t.Fatalf("unexpected owner controls for %q: %+v", body, v)
		}
	}
	checkCollapsed("", true, true, false)
	checkCollapsed(reset, true, true, false)
	setDeviceCollapsed := func(value string) {
		db.MustExec(`UPDATE device_profile SET profile=JSON_SET(profile, '$.stream.controls.default_collapsed', CAST(? AS JSON)) WHERE device_id='controls125'`, value)
	}
	setDeviceCollapsed("false")
	checkCollapsed("", false, false, false)
	checkCollapsed(reset, false, false, false)
	setDeviceCollapsed("true")
	checkCollapsed(`{"device_id":"controls125","controls":{"default_collapsed":false}}`, false, true, true)
	checkCollapsed("", false, true, true)
	checkCollapsed(reset, true, true, false)
	checkCollapsed("", true, true, false)
	for _, tc := range []struct {
		patch string
		valid bool
	}{
		{`{"center":{"label":"灯"},"keys":[{"slot":"k1","label":"🔔"}]}`, true},
		{`{"center":{"label":"一键回中"},"keys":[{"slot":"k7","label":"远程控制测🔔"}]}`, true},
		{`{"center":{"label":""}}`, false},
		{`{"keys":[{"slot":"k1","label":""}]}`, false},
		{`{"center":{"label":"一键回中🔔"}}`, false},
		{`{"keys":[{"slot":"k7","label":"远程控制测试🔔"}]}`, false},
	} {
		body := `{"device_id":"controls125","controls":` + tc.patch + `}`
		if tc.valid {
			request(body, 200, 200)
		} else {
			request(body, 400, 40000)
		}
	}
	const save = `{"device_id":"controls125","controls":{"center":{"label":"开始"}}}`
	for _, bad := range []string{
		`{"device_id":"controls125","device_id":"controls125","reset":true}`,
		`{"device_id":"controls125","controls":{},"controls":{}}`,
		`{"device_id":"controls125","reset":false,"reset":true}`,
		`{"DEVICE_ID":"controls125","reset":true}`,
		`{"device_id":"controls125","Controls":{}}`,
		`{"device_id":"controls125","RESET":true}`,
		`{"device_id":"controls125","other":true,"reset":true}`,
		`{"device_id":"   ","reset":true}`,
		`{"device_id":"a\nb","reset":true}`,
		`{"device_id":"` + strings.Repeat("a", 65) + `","reset":true}`,
		`{"device_id":"controls125","controls":{"center":{"label":"` + string([]byte{0xff}) + `"}}}`,
		save + "{}", `{"device_id":"controls125","reset":true,"controls":{}}`, `{"device_id":"controls125","controls":null}`, reset + strings.Repeat(" ", 16384)} {
		request(bad, 400, 40000)
	}
	request(strings.Replace(save, "controls125", "  controls125  ", 1), 200, 200)
	request(save, 200, 200)
	if v := request("", 200, 200); !v.CanEdit || !v.HasOverride || v.Effective.Center.Label != "开始" || v.DeviceDefault.Center.Label != "启动" {
		t.Fatal(v)
	}
	if v := request(reset, 200, 200); v.HasOverride || v.Effective.Center.Label != "启动" {
		t.Fatal(v)
	}
	request(save, 200, 200)
	ownerToken := httptest.NewRecorder()
	r.ServeHTTP(ownerToken, httptest.NewRequest("GET", "/v1/user/device/rtc-token?device_id=controls125", nil))
	var tokenResponse struct {
		Data struct{ Token json.RawMessage }
	}
	if ownerToken.Code != 200 || json.Unmarshal(ownerToken.Body.Bytes(), &tokenResponse) != nil {
		t.Fatal("missing owner rtc-token")
	}
	checkConnectToken(t, tokenResponse.Data.Token)
	user = guest
	request("", 403, 40300)
	db.MustExec(`INSERT INTO device_shares(token_digest,binding_id,binding_revision,device_id,owner_id,expires_at,claimed_by) SELECT RANDOM_BYTES(32),id,binding_revision,device_id,user_id,UNIX_TIMESTAMP()+60,? FROM device_bind WHERE device_id="controls125"`, guest)
	if v := request("", 200, 200); v.CanEdit || !v.HasOverride || v.Effective.Center.Label != "开始" || v.DeviceDefault != nil {
		t.Fatal(v)
	}
	legacy := httptest.NewRecorder()
	r.ServeHTTP(legacy, httptest.NewRequest("GET", "/v1/user/device/rtc-token?device_id=controls125", nil))
	if legacy.Code != 403 || !strings.Contains(legacy.Body.String(), `"code":40300`) {
		t.Fatal("guest allowed legacy device token")
	}
	list := httptest.NewRecorder()
	r.ServeHTTP(list, httptest.NewRequest("GET", "/v1/user/device/shares", nil))
	var received struct {
		Data []struct {
			WatchLease bool `json:"watch_lease_v1"`
		}
	}
	if list.Code != 200 || json.Unmarshal(list.Body.Bytes(), &received) != nil || len(received.Data) != 1 || !received.Data[0].WatchLease {
		t.Fatal("missing legacy playback compatibility flag")
	}
	request(save, 403, 40300)
	request(reset, 403, 40300)
	db.MustExec("UPDATE device_bind SET user_id=?,binding_revision=binding_revision+1 WHERE device_id='controls125'", guest)
	if v := request("", 200, 200); !v.CanEdit || v.HasOverride || v.Effective.Center.Label != "启动" {
		t.Fatal(v)
	}
}

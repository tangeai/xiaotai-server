package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	callhandler "thing-connect/call-server/handler"
	devhandler "thing-connect/device-server/handler"
	"thing-connect/internal/cache"
	callservice "thing-connect/internal/call"
	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/mqttc"
	"thing-connect/internal/service"
	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/userauth"
	voiphandler "thing-connect/voip-server/handler"
)

// Assemble the same global account-state guard and route authentication used by
// the running services, against real SQL bindings and actual contacts handlers.
func TestAccountStateAcrossCallAndVoipHTTP(t *testing.T) {
	cs := newCallSuite(t)
	result, err := cs.sqlDB.Exec(`INSERT INTO users(email,password) VALUES (?,?)`, fmt.Sprintf("auth-chain-%d@example.test", time.Now().UnixNano()), "unused-test-password-hash")
	if err != nil {
		t.Fatal(err)
	}
	uid, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.sqlDB.Exec(`DELETE FROM users WHERE id=?`, uid) })
	device := uniqueDeviceID(t)
	cs.seedDevice(t, device, uid)
	r := accountRouter(cs)
	server := httptest.NewServer(r)
	defer server.Close()
	token := func(revision int) string {
		claims := jwt.MapClaims{"user_id": uid, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
		if revision > 0 {
			claims["auth_revision"] = revision
		}
		signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cs.cfg.JWTSecret))
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	legacy, old, fresh := token(0), token(1), token(2)
	check := func(t *testing.T, signed string, want int) {
		t.Helper()
		for _, service := range []string{"call", "voip"} {
			req, err := http.NewRequest(http.MethodGet, server.URL+"/v1/"+service+"/user/contacts?device_id="+device, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+signed)
			response, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			var body struct {
				Code int `json:"code"`
			}
			decodeErr := json.NewDecoder(response.Body).Decode(&body)
			response.Body.Close()
			wantCode := want
			if service == "voip" && want == http.StatusOK {
				wantCode = 0
			}
			if decodeErr != nil || response.StatusCode != want || body.Code != wantCode {
				t.Fatalf("%s HTTP=%d code=%d decode=%v want=%d", service, response.StatusCode, body.Code, decodeErr, want)
			}
		}
	}
	t.Run("invalid credentials", func(t *testing.T) {
		for _, values := range []jwt.MapClaims{
			{"user_id": uid},
			{"user_id": uid, "device_id": nil, "exp": time.Now().Add(time.Hour).Unix()},
			{"user_id": float64(uid) + 0.5, "exp": time.Now().Add(time.Hour).Unix()},
		} {
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, values).SignedString([]byte(cs.cfg.JWTSecret))
			if err != nil {
				t.Fatal(err)
			}
			check(t, raw, 401)
		}
	})
	t.Run("redis revocation and activity", func(t *testing.T) {
		ctx := context.Background()
		r := gin.New()
		var active []int64
		r.GET("/", userauth.Session(cs.cfg.JWTSecret, mysqlstore.NewUserStore(cs.sqlDB), cache.UserRevocations{Client: cs.rdb}, func(id int64) { active = append(active, id) }), func(c *gin.Context) { c.Status(204) })
		request := func(want int) {
			t.Helper()
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Authorization", "Bearer "+old)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != want {
				t.Fatalf("HTTP %d want %d", w.Code, want)
			}
		}
		request(204)
		for _, key := range []string{"disabled", "revoked_after"} {
			k := fmt.Sprintf("thingconnect:user:%s:%d", key, uid)
			if err := cs.rdb.Set(ctx, k, time.Now().Unix(), time.Minute).Err(); err != nil {
				t.Fatal(err)
			}
			request(401)
			if err := cs.rdb.Del(ctx, k).Err(); err != nil {
				t.Fatal(err)
			}
		}
		if len(active) != 1 || active[0] != uid {
			t.Fatal("activity must be recorded only after all checks pass")
		}
	})
	t.Run("initial-and-legacy", func(t *testing.T) { check(t, legacy, 200); check(t, old, 200) })
	if _, err := cs.sqlDB.Exec(`UPDATE users SET auth_revision=2 WHERE id=?`, uid); err != nil {
		t.Fatal(err)
	}
	t.Run("revision-invalidates-both-old-forms", func(t *testing.T) { check(t, legacy, 401); check(t, old, 401); check(t, fresh, 200) })
	if _, err := cs.sqlDB.Exec(`UPDATE users SET status=0 WHERE id=?`, uid); err != nil {
		t.Fatal(err)
	}
	t.Run("disabled-account", func(t *testing.T) { check(t, fresh, 401) })
	if _, err := cs.sqlDB.Exec(`UPDATE users SET status=1,auth_revision=3 WHERE id=?`, uid); err != nil {
		t.Fatal(err)
	}
	t.Run("reenabling-does-not-revive-old-token", func(t *testing.T) { check(t, fresh, 401); check(t, token(3), 200) })
}

func accountRouter(cs *callSuite) *gin.Engine {
	r := gin.New()
	r.Use(userauth.EnforceState(mysqlstore.NewUserStore(cs.sqlDB), cs.cfg.JWTSecret))
	calls := callservice.NewService(callPresenceOK, cache.NewCallRooms(cs.rdb), mqttc.NewCallNotifier(cs.broker))
	callhandler.NewServer(cs.cfg, cs.sqlDB, calls, cs.broker, mysqlstore.NewDeviceStore(cs.sqlDB), mysqlstore.NewCallCleanupStore(cs.sqlDB), mysqlstore.NewVoipAuthorizations(cs.sqlDB)).Register(r)
	voiphandler.NewServer(cs.cfg, cs.sqlDB, cs.rdb, cs.broker, deviceprofile.NewService(mysqlstore.NewDeviceProfileStore(cs.sqlDB)), nil, cache.WeChatRefreshGate(cs.rdb), mysqlstore.NewVoipAuthorizations(cs.sqlDB), mysqlstore.NewVoipSharedRooms(cs.sqlDB), cache.NewVoipSharedCallAttempts(cs.rdb)).Register(r)
	return r
}

// TestProvisioningJWTBoundary exercises the HTTP portion of stability lab A.
// A fixture supplies the binding in place of the external MQTT handshake.
func TestProvisioningJWTBoundary(t *testing.T) {
	cs := newCallSuite(t)
	calls := accountRouter(cs)
	devices := gin.New()
	svc := service.NewDeviceService(mysqlstore.NewDeviceStore(cs.sqlDB), mysqlstore.NewCacheStore(cs.rdb), cs.cfg.JWTSecret, service.DefaultServiceConfig())
	devhandler.NewServer(svc).Register(devices)
	server := httptest.NewServer(devices)
	defer server.Close()
	mac := uniqueMAC()
	report, err := svc.Report(context.Background(), "127.0.0.1", service.ReportHeaders{}, mac, "")
	if err != nil {
		t.Fatal(err)
	}
	request := func(r *gin.Engine, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	t.Run("temporary TTS", func(t *testing.T) {
		w := request(devices, "/v1/device/tts?code="+report.Code, report.TempToken)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "audio/pcm") || w.Body.Len() == 0 || w.Body.Len()%2 != 0 {
			t.Fatalf("TTS HTTP=%d bytes=%d", w.Code, w.Body.Len())
		}
	})
	check := func(label, token string, status int) {
		for _, path := range []string{"/v1/voip/device/contacts", "/v1/call/room", "/v1/call/device/contacts"} {
			t.Run(label+path, func(t *testing.T) {
				w := request(calls, path, token)
				var body apiResp
				want := status
				if status == 200 && strings.HasPrefix(path, "/v1/voip/") {
					want = 0
				}
				if json.Unmarshal(w.Body.Bytes(), &body) != nil || w.Code != status || body.Code != want {
					t.Fatalf("HTTP=%d code=%d want %d/%d", w.Code, body.Code, status, want)
				}
				if status == 401 && body.Msg != "设备登录凭证无效或已过期" {
					t.Fatal("missing device authentication error")
				}
				if status == 200 && strings.HasSuffix(path, "contacts") {
					var data struct{ Contacts []json.RawMessage }
					if json.Unmarshal(body.Data, &data) != nil || data.Contacts == nil || len(data.Contacts) != 0 {
						t.Fatal("expected empty contacts")
					}
				} else if status == 200 && len(body.Data) > 0 && string(body.Data) != "null" {
					t.Fatal("expected no room")
				}
			})
		}
	}
	check("temporary", report.TempToken, 401)
	id := uniqueDeviceID(t)
	cs.seedDevice(t, id, 42)
	if _, err := cs.sqlDB.Exec("UPDATE device_bind SET mac=? WHERE device_id=?", mac, id); err != nil {
		t.Fatal(err)
	}
	formal := signToken(t, &suite{devSrv: server}, id, "key-"+id)
	if formal.Code != 200 {
		t.Fatalf("device token code=%d", formal.Code)
	}
	check("formal", dataString(t, formal, "mqtt_token"), 200)
	for _, tc := range []struct {
		name   string
		claims jwt.MapClaims
	}{
		{"missing-exp", jwt.MapClaims{"device_id": id}},
		{"mixed", jwt.MapClaims{"device_id": id, "user_id": nil, "exp": time.Now().Add(time.Minute).Unix()}},
	} {
		raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, tc.claims).SignedString([]byte(cs.cfg.JWTSecret))
		if err != nil {
			t.Fatal(err)
		}
		check(tc.name, raw, 401)
	}
}

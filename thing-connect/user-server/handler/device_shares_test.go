package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"thing-connect/internal/apiresp"
	"thing-connect/internal/bindlimit"
	"thing-connect/internal/cache"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/service"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/userauth"
)

func TestGuestForbiddenShareAndResetRoutes(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { db.Close() })
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { rdb.Close() })
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	service.RegisterErrors()
	policy, err := cfg.BindAttempt.Policy()
	if err != nil {
		t.Fatal(err)
	}
	limiter, err := bindlimit.New(&cache.BindAttemptStore{Client: rdb}, policy)
	if err != nil {
		t.Fatal(err)
	}
	store := mysql.NewCacheStore(rdb)
	users := service.NewUserService(mysql.NewUserStore(db), store, nil, nil, cfg.JWTSecret, service.DefaultServiceConfig())
	bind := service.NewBindService(mysql.NewBindStore(db), store, nil, limiter, service.DefaultServiceConfig(), testenv.DiscardWatchRevokes{})
	shares, err := deviceshare.New(mysql.NewDeviceShares(db), watchPresence{}, deviceshare.Policy{InviteTTLMinutes: 15}, testenv.DiscardWatchRevokes{})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	auth := userauth.Session(cfg.JWTSecret, mysql.NewUserStore(db), cache.UserRevocations{Client: rdb}, nil)
	NewServer(users, bind, nil, watchPresence{}, auth, []string{"ai", "voip", "call"}).Register(r)
	RegisterDeviceShares(r, auth, shares)

	device := fmt.Sprintf("share-%d", time.Now().UnixNano())
	account := func(role string) (int64, string) {
		t.Helper()
		res := db.MustExec("INSERT INTO users(email,password) VALUES(?,'fixture')", role+"-"+device+"@fixture.test")
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.MustExec("DELETE FROM users WHERE id=?", id) })
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"user_id": id, "auth_revision": 1, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		}).SignedString([]byte(cfg.JWTSecret))
		if err != nil {
			t.Fatal(err)
		}
		return id, token
	}
	ownerID, owner := account("owner")
	_, guest := account("guest")
	db.MustExec("INSERT INTO device_pool(device_id,device_key,status) VALUES(?,'fixture',1)", device)
	t.Cleanup(func() {
		for _, table := range []string{"cleanup_outbox", "device_shares", "device_bind_log", "device_bind", "device_pool"} {
			db.MustExec("DELETE FROM "+table+" WHERE device_id=?", device)
		}
	})
	db.MustExec("INSERT INTO device_bind(device_id,device_name,user_id,last_user_id,bind_time) VALUES(?,'fixture',?,?,NOW())", device, ownerID, ownerID)

	request := func(token, method, path string, body any, status, code int, data any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, "/v1/user/device/"+path, &buf)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var result struct {
			Code int
			Data json.RawMessage
		}
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Code != status || result.Code != code {
			t.Fatalf("%s %s: got %d/%d, want %d/%d", method, path, w.Code, result.Code, status, code)
		}
		if strings.HasPrefix(path, "shares") && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: missing no-store", method, path)
		}
		if data != nil && json.Unmarshal(result.Data, data) != nil {
			t.Fatalf("%s %s: invalid data", method, path)
		}
	}
	payload := gin.H{"device_id": device}
	var first, pending deviceshare.Invite
	var grant struct {
		ID int64 `json:"share_id,string"`
	}
	request(owner, "POST", "shares/invites", payload, 200, 200, &first)
	request(guest, "POST", "shares/claim", gin.H{"token": first.Token}, 200, 200, &grant)
	request(owner, "POST", "shares/invites", payload, 200, 200, &pending)
	if grant.ID <= 0 || grant.ID != first.ID || pending.ID <= 0 || pending.ID == grant.ID {
		t.Fatal("invalid invitation or grant IDs")
	}

	manage := "shares/manage?device_id=" + device
	readState := func() []deviceshare.ManagedShare {
		t.Helper()
		var owned []service.DeviceInfo
		request(owner, "GET", "list", nil, 200, 200, &owned)
		if len(owned) != 1 || owned[0].DeviceID != device {
			t.Fatal("owner binding changed")
		}
		var received []deviceshare.Device
		request(guest, "GET", "shares", nil, 200, 200, &received)
		if len(received) != 1 || received[0].DeviceID != device || received[0].ShareID != grant.ID {
			t.Fatal("guest access changed")
		}
		var count int
		if err := db.Get(&count, "SELECT COUNT(*) FROM cleanup_outbox WHERE device_id=?", device); err != nil || count != 0 {
			t.Fatalf("cleanup_outbox count=%d err=%v", count, err)
		}
		var rows []deviceshare.ManagedShare
		request(owner, "GET", manage, nil, 200, 200, &rows)
		return rows
	}
	before := readState()
	if len(before) != 2 || before[0].ID != pending.ID || before[0].Claimed || before[1].ID != grant.ID || !before[1].Claimed {
		t.Fatal("expected pending invitation and active grant")
	}
	for _, tc := range []struct {
		method, path string
		body         any
		status, code int
	}{
		{"POST", "shares/invites", payload, 403, 40300},
		{"GET", manage, nil, 403, 40300},
		{"DELETE", fmt.Sprintf("shares/invites/%d", pending.ID), nil, 404, 40401},
		{"DELETE", fmt.Sprintf("shares/grants/%d", grant.ID), nil, 404, 40401},
		{"DELETE", "reset", payload, 404, apiresp.CodeDeviceNotFound},
	} {
		t.Log(tc.method, tc.path)
		request(guest, tc.method, tc.path, tc.body, tc.status, tc.code, nil)
		if !slices.Equal(before, readState()) {
			t.Fatalf("%s %s changed owner share records", tc.method, tc.path)
		}
	}
}

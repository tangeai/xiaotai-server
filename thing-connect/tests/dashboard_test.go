package tests

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	agent "thing-connect/ai-server/handler"
	"thing-connect/internal/ai"
	"thing-connect/internal/cache"
	"thing-connect/internal/deviceshare"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/recognition"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/testenv"
	"thing-connect/internal/tirtcapi"
	"thing-connect/internal/userauth"
	rec "thing-connect/recognition-server/handler"
	user "thing-connect/user-server/handler"
)

// Only the external role provider is simulated. No SDK credentials are used.
type dashboardCloud struct{ *tirtcapi.AgentAPIClient }

func (dashboardCloud) GetRole(ctx context.Context, id string) (*tirtcapi.Role, error) {
	select {
	case <-time.After(25 * time.Millisecond):
		return &tirtcapi.Role{ID: id, Name: id}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Run separately with a built H5 client, Chromium and an isolated test database.
func TestDashboardBrowser(t *testing.T) {
	rounds := os.Getenv("DASHBOARD_ROUNDS")
	if rounds == "" {
		t.Skip("set DASHBOARD_ROUNDS to run the browser benchmark")
	}
	s := newSuite(t)
	cfg := loadConfig(t)
	db := s.sqlDB
	r := gin.New()
	shares, err := deviceshare.New(mysql.NewDeviceShares(db), redisview.DeviceList{Client: s.rdb}, deviceshare.Policy{InviteTTLMinutes: deviceshare.DefaultMinutes}, testenv.DiscardWatchRevokes{})
	if err != nil {
		t.Fatal(err)
	}
	user.RegisterDeviceShares(r, userauth.Session(cfg.JWTSecret, mysql.NewUserStore(db), cache.UserRevocations{Client: s.rdb}, nil), shares)
	h := agent.NewAgentHandler(dashboardCloud{}, mysql.NewRoleBindingStore(db), mysql.NewUserRoleStore(db), mysql.NewUserResourceStore(db), "default", "", nil, nil)
	h.SetDeviceRoleSummary(ai.NewDeviceRoleSummary(mysql.NewDeviceAccess(db)))
	h.Register(r, cfg.JWTSecret)
	rec.Register(r, cfg.JWTSecret, recognition.New(mysql.NewRecognitionStore(db), nil, recognition.DefaultConfig()))
	srv := httptest.NewServer(r)
	defer srv.Close()
	for _, size := range [][2]int{{1, 0}, {1, 1}, {10, 2}, {20, 0}, {50, 10}} {
		n, guests := size[0], size[1]
		t.Run(fmt.Sprintf("%d-%d", n, guests), func(t *testing.T) {
			run := func(q string, args ...any) int64 {
				result, e := db.Exec(q, args...)
				if e != nil {
					t.Fatal(e)
				}
				id, e := result.LastInsertId()
				if e != nil {
					t.Fatal(e)
				}
				return id
			}
			viewer := run("INSERT INTO users(email,password,bind_quota) VALUES('cards-viewer@fixture.test','fixture',100)")
			owner := run("INSERT INTO users(email,password,bind_quota) VALUES('cards-owner@fixture.test','fixture',100)")
			t.Cleanup(func() {
				run("DELETE FROM device_shares WHERE owner_id=?", owner)
				run("DELETE FROM ai_device_role WHERE user_id IN (?,?)", owner, viewer)
				run("DELETE FROM ai_user_role WHERE user_id IN (?,?)", owner, viewer)
				run("DELETE FROM recognition_device WHERE device_id IN (SELECT device_id FROM device_bind WHERE user_id IN (?,?))", owner, viewer)
				run("DELETE FROM device_pool WHERE device_id IN (SELECT device_id FROM device_bind WHERE user_id IN (?,?))", owner, viewer)
				run("DELETE FROM device_bind WHERE user_id IN (?,?)", owner, viewer)
				run("DELETE FROM users WHERE id IN (?,?)", owner, viewer)
			})
			for i := 0; i < n; i++ {
				id := fmt.Sprintf("dev%d", i)
				key := "online:sn_" + id
				if e := s.rdb.Set(context.Background(), key, "1", time.Hour).Err(); e != nil {
					t.Fatal(e)
				}
				t.Cleanup(func() { s.rdb.Del(context.Background(), key) })
				uid := viewer
				if i >= n-guests {
					uid = owner
				}
				run("INSERT INTO device_pool(device_id,device_key,status) VALUES(?,'fixture',1)", id)
				run("INSERT INTO device_bind(device_id,device_name,user_id,last_user_id,bind_time) VALUES(?,?,?,?,NOW())", id, fmt.Sprintf("设备%d", i), uid, uid)
				run(`INSERT INTO recognition_device(device_id,bind_id,policy) SELECT device_id,CONCAT(id,':',binding_revision),'{"enabled":true}' FROM device_bind WHERE device_id=?`, id)
				if uid == owner {
					invite, e := shares.CreateInvite(context.Background(), owner, id)
					if e != nil {
						t.Fatal(e)
					}
					if _, e = shares.ClaimInvite(context.Background(), viewer, invite.Token); e != nil {
						t.Fatal(e)
					}
				}
			}
			token, e := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"user_id": viewer, "auth_revision": 1, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(cfg.JWTSecret))
			if e != nil {
				t.Fatal(e)
			}
			for _, distinct := range []bool{false, true} {
				if distinct {
					run("INSERT INTO ai_user_role(user_id,role_id) SELECT user_id,CONCAT('R',device_id) FROM device_bind WHERE user_id IN (?,?)", owner, viewer)
					run("INSERT INTO ai_device_role(device_id,user_id,role_id,binding_revision) SELECT device_id,user_id,CONCAT('R',device_id),binding_revision FROM device_bind WHERE user_id IN (?,?)", owner, viewer)
				}
				cmd := exec.Command("node", "../../thing-connect-client/tests/device-load.browser.cjs", strconv.Itoa(n), strconv.Itoa(guests), strconv.FormatBool(distinct))
				cmd.Env = append(os.Environ(), "ROUNDS="+rounds, "DASHBOARD_TOKEN="+token, "LIST_URL="+s.usrSrv.URL, "CARD_URL="+srv.URL)
				output, e := cmd.CombinedOutput()
				t.Log(string(output))
				if e != nil {
					t.Fatal(e)
				}
			}
		})
	}
}

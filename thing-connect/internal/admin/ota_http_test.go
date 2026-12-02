package admin

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	casbin "github.com/casbin/casbin/v3"
	model "github.com/casbin/casbin/v3/model"
	"github.com/gin-gonic/gin"

	"thing-connect/internal/ota"
)

func TestOTAPermissionsAndUploadCapability(t *testing.T) {
	policy, err := model.NewModelFromString(rbacModel)
	if err != nil {
		t.Fatal(err)
	}
	enforcer, err := casbin.NewEnforcer(policy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = enforcer.AddPolicy("support", "ota.read"); err != nil {
		t.Fatal(err)
	}
	if _, err = enforcer.AddGroupingPolicy(subjectForUser(1), "support"); err != nil {
		t.Fatal(err)
	}
	files, err := NewOTAFiles(defaultOTAConfig())
	if err != nil {
		t.Fatal(err)
	}
	s := HTTPServer{access: &AccessController{e: enforcer}, otaFiles: files}
	router := gin.New()
	g := router.Group("/admin/v1", func(c *gin.Context) { c.Set(identityKey, AccessIdentity{UserID: 1}) })
	s.registerOTA(g)
	for _, tc := range []struct {
		method, path string
		status       int
	}{{"GET", "upload-capability", 200}, {"POST", "releases", 403}, {"PUT", "releases/id", 403}, {"POST", "releases/id/status", 403}, {"DELETE", "releases/id", 403}, {"POST", "devices/id/notify-check", 403}, {"POST", "files", 403}, {"POST", "files/authorize", 403}} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(tc.method, "/admin/v1/ota/"+tc.path, nil))
		if w.Code != tc.status {
			t.Fatalf("%s status %d", tc.path, w.Code)
		}
		if tc.status == 200 && !strings.Contains(w.Body.String(), `"can_publish":false`) {
			t.Fatal(w.Body.String())
		}
	}
	if _, err = enforcer.AddPolicy("support", "ota.write"); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/admin/v1/ota/files", nil))
	if w.Code != 400 || !strings.Contains(w.Body.String(), ErrOTAStorageDisabled.Error()) {
		t.Fatal(w.Body.String())
	}
}

type firmwareDraftStore struct{ OTACommandStore }

func (firmwareDraftStore) Create(context.Context, ota.Release, AuditEvent) error { return nil }

func TestFirmwareDraftVersionAndBuildNumber(t *testing.T) {
	server := HTTPServer{ota: &OTAService{store: firmwareDraftStore{}}}
	router := gin.New()
	router.POST("/ota/releases", func(c *gin.Context) { c.Set(identityKey, AccessIdentity{UserID: 1}) }, server.saveFirmware)
	for _, tc := range []struct {
		version, field string
		status         int
		build          uint32
	}{
		{"2.0.0", "", 200, 1}, {"2.0.0", `,"build_number":0`, 400, 0}, {"2.0.0", `,"build_number":112`, 200, 112},
		{"", "", 400, 0}, {"1.2.0xxxx.xx", "", 400, 0},
	} {
		body := `{"reason":"测试","release":{"board_model":"board","chip_model":"chip","firmware_version":"` + tc.version + `","download_url":"http://cdn.test/fw","file_size":1,"sha256":"` + strings.Repeat("a", 64) + `"` + tc.field + `}}`
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/ota/releases", strings.NewReader(body)))
		var result struct{ Data ota.Release }
		if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Data.BuildNumber != tc.build {
			t.Fatal(tc, w.Body.String())
		}
	}
}

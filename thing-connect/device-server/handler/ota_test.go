package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"thing-connect/internal/ota"
)

type otaStub struct {
	err      error
	releases []ota.Release
	progress int
}

func (s *otaStub) CheckCandidates(context.Context, string, ota.CheckInput) ([]ota.Release, error) {
	return s.releases, s.err
}

func (s *otaStub) RecordStatus(_ context.Context, _ string, r ota.StatusReport) error {
	s.progress = r.Progress
	return s.err
}

func (s *otaStub) RequireBound(context.Context, string) error { return s.err }
func (s *otaStub) WakeOTA(context.Context, string) error      { return s.err }
func TestOTARoutes(t *testing.T) {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"device_id": "allowed", "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte("test"))
	if err != nil {
		t.Fatal(err)
	}
	store := &otaStub{}
	r := gin.New()
	RegisterOTA(r, ota.New(store, store), "test", "test-internal")
	check := "/v1/device/ota/check"
	notify := "/v1/internal/ota/notify-check"
	body := `{"board_model":"board","chip_model":"chip","firmware_version":"1.0.0"}`
	id := `{"device_id":"allowed"}`
	post := func(path, body, auth string, status, code int) map[string]any {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+auth)
		req.Header.Set("X-Internal-Key", auth)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var result struct {
			Code int
			Data map[string]any
		}
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Code != status || result.Code != code {
			t.Fatalf("%s: HTTP %d %s", path, w.Code, w.Body.String())
		}
		return result.Data
	}
	post(check, body, "", 401, 401)
	post(check, body, "invalid", 401, 401)
	temporary := mintTempToken(t, "test", "tmp_12345678")
	post(check, body, temporary, 401, 401)
	post("/v1/device/ota/status", body, temporary, 401, 401)
	post(check, `{"unexpected":true}`, token, 400, 40000)
	post(check, strings.Repeat(" ", 8192)+body, token, 400, 40000)
	store.err = ota.ErrUnbound
	post(check, body, token, 410, 6006)
	store.err = nil
	if got := post(check, body, token, 200, 200); len(got) != 1 || got["has_update"] != false {
		t.Fatal(got)
	}
	post(check, `{"board_model":"board","chip_model":"chip","firmware_family":"xiaotai","firmware_version":"2.3.2","build_number":112}`, token, 200, 200)
	post(check, `{"board_model":"board","chip_model":"chip","firmware_version":"2.3.2","build_number":-1}`, token, 400, 40000)
	for _, status := range []string{"published", "canary"} {
		store.releases = []ota.Release{{Hardware: ota.Hardware{BoardModel: "board", ChipModel: "chip"}, FirmwareVersion: "2.0.0", BuildNumber: 110, DownloadURL: "http://cdn.example.test/fw.bin", PublishStatus: status, Allowlist: []string{"allowed"}}}
		got := post(check, body, token, 200, 200)
		_, legacy := got["version"]
		if legacy || got["url"] != "http://cdn.example.test/fw.bin" || got["firmware_version"] != "2.0.0" || got["build_number"] != float64(110) {
			t.Fatal(status)
		}
	}
	store.releases[0].FirmwareFamily = "team/repo"
	for _, tc := range []struct {
		family string
		match  bool
	}{{"", false}, {"Team/repo", false}, {" team/repo ", true}} {
		payload := strings.Replace(body, `"board_model"`, `"firmware_family":"`+tc.family+`","board_model"`, 1)
		if got := post(check, payload, token, 200, 200); got["has_update"] != tc.match {
			t.Fatalf("family %q: %v", tc.family, got)
		}
	}
	post("/v1/device/ota/status", `{"board_model":"board","chip_model":"chip","release_id":"0608dcdc-248b-4716-9488-120000000000","current_version":"2.0.0","target_version":"2.0.0","progress":15,"status":"succeeded"}`, token, 200, 200)
	if store.progress != 100 {
		t.Fatal(store.progress)
	}
	post(notify, id, "", 403, 40301)
	for _, tc := range []struct {
		err          error
		status, code int
	}{{ota.ErrUnbound, 410, 6006}, {ota.ErrOffline, 409, 6002}, {ota.ErrTimeout, 504, 5001}, {nil, 200, 200}} {
		store.err = tc.err
		post(notify, id, "test-internal", tc.status, tc.code)
	}
}

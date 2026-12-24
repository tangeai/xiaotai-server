package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"thing-connect/internal/deviceprofile"
)

type profileReporterStub struct {
	id     string
	report deviceprofile.ReportInput
	err    error
}

func (s *profileReporterStub) ReportDevice(_ context.Context, id string, report deviceprofile.ReportInput) error {
	s.id = id
	s.report = report
	return s.err
}
func TestMediaProfileHTTPIdentityAndErrors(t *testing.T) {
	sign := func(claims jwt.MapClaims) string {
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("media-test-secret"))
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	device := sign(jwt.MapClaims{"device_id": "device-a", "exp": time.Now().Add(time.Hour).Unix()})
	tests := []struct {
		name, token, body string
		failure           error
		status, code      int
		called            bool
	}{
		{"profile with firmware family", device, `{"profiles":{"stream":{}},"firmware_family":"repo"}`, nil, 200, 200, true},
		{"valid", device, `{"profiles":{"stream":{}}}`, nil, 200, 200, true},
		{"null version", device, `{"firmware_version":null,"profiles":{"stream":{}}}`, nil, 200, 200, true},
		{"negative build", device, `{"build_number":-1,"profiles":{"stream":{}}}`, nil, 400, 40000, false},
		{"fractional build", device, `{"build_number":1.3,"profiles":{"stream":{}}}`, nil, 400, 40000, false},
		{"metadata", device, `{"hardware":{"chip_model":"任意芯片值","board_model":"任意开发板值","hw_rev":"1.3"},"build_number":112,"firmware_version":"1.4.2","profiles":{"stream":{}}}`, nil, 200, 200, true},
		{"missing token", "", `{}`, nil, 401, 401, false},
		{"user token", sign(jwt.MapClaims{"user_id": 1, "exp": time.Now().Add(time.Hour).Unix()}), `{}`, nil, 401, 401, false},
		{"temporary token", sign(jwt.MapClaims{"device_id": "tmp_fake", "exp": time.Now().Add(time.Hour).Unix()}), `{}`, nil, 401, 401, false},
		{"missing expiry", sign(jwt.MapClaims{"device_id": "device-a"}), `{}`, nil, 401, 401, false},
		{"expired", sign(jwt.MapClaims{"device_id": "device-a", "exp": 1}), `{}`, nil, 401, 401, false},
		{"spoof identity", device, `{"device_id":"device-b","profiles":{"stream":{}}}`, nil, 400, 40000, false},
		{"trailing body", device, `{} {}`, nil, 400, 40000, false},
		{"oversized", device, strings.Repeat(" ", 17000) + `{}`, nil, 400, 40000, false},
		{"validation", device, `{}`, deviceprofile.ErrInvalid, 400, 40000, true},
		{"unbound", device, `{}`, deviceprofile.ErrUnbound, 410, 6006, true},
		{"storage failure", device, `{}`, errors.New("mysql private password secret"), 500, 50000, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reporter := &profileReporterStub{err: tt.failure}
			r := gin.New()
			RegisterDeviceProfile(r, reporter, "media-test-secret")
			req := httptest.NewRequest("POST", "/v1/device/profile", strings.NewReader(tt.body))
			req.Header.Set("Authorization", "Bearer "+tt.token)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var body struct {
				Code int `json:"code"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if w.Code != tt.status || body.Code != tt.code || (reporter.id != "") != tt.called {
				t.Fatalf("status=%d body=%s caller=%q", w.Code, w.Body.String(), reporter.id)
			}
			if tt.called && reporter.id != "device-a" {
				t.Fatal("identity was not taken from JWT")
			}
			if tt.name == "metadata" && (reporter.report.Hardware == nil || reporter.report.Hardware.ChipModel == nil ||
				reporter.report.BuildNumber == nil || *reporter.report.BuildNumber != 112 || reporter.report.Hardware.HWRev == nil || *reporter.report.Hardware.HWRev != "1.3" || reporter.report.Hardware.BoardModel == nil || *reporter.report.Hardware.ChipModel != "任意芯片值" ||
				*reporter.report.Hardware.BoardModel != "任意开发板值" || reporter.report.FirmwareVersion == nil ||
				*reporter.report.FirmwareVersion != "1.4.2") {
				t.Fatalf("metadata not decoded: %+v", reporter.report)
			}
			if strings.Contains(w.Body.String(), "password") {
				t.Fatal("internal error leaked")
			}
		})
	}
}

type controlsProfileStore struct{ deviceprofile.Store }

func (controlsProfileStore) Replace(context.Context, string, deviceprofile.ReportInput) (bool, error) {
	return true, nil
}

func TestDeviceProfileControlLabels(t *testing.T) {
	const secret = "media-test-secret"
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"device_id": "device-a", "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	RegisterDeviceProfile(r, deviceprofile.NewService(controlsProfileStore{}), secret)
	for _, tc := range []struct {
		center, key  string
		status, code int
	}{
		{"灯", "🔔", 200, 200}, {"一键回中", "远程控制测🔔", 200, 200},
		{"", "灯", 400, 40000}, {"灯", "", 400, 40000}, {"一键回中🔔", "灯", 400, 40000}, {"灯", "远程控制测试🔔", 400, 40000},
	} {
		body := `{"profiles":{"stream":{"controls":{"center":{"label":"` + tc.center + `"},"keys":[{"slot":"k7","label":"` + tc.key + `"}]}}}}`
		req := httptest.NewRequest("POST", "/v1/device/profile", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var result struct{ Code int }
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Code != tc.status || result.Code != tc.code {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
}

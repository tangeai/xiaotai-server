package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/service"
	"thing-connect/internal/store"
)

type deviceNameStore struct {
	store.UserStore
	writes []string
}

func (s *deviceNameStore) UpdateDeviceName(_ context.Context, userID int64, deviceID, name string) (bool, error) {
	s.writes = append(s.writes, name)
	return userID == 7 && deviceID == "fixture", nil
}

func TestPutDeviceNameCodePoints(t *testing.T) {
	for _, name := range []string{strings.Repeat("😀", 13), "设备名称测试一二三四五六😀"} {
		t.Run(name, func(t *testing.T) {
			names := &deviceNameStore{}
			server := Server{
				userSvc: service.NewUserService(names, nil, nil, nil, "", service.ServiceConfig{}),
				auth:    func(c *gin.Context) { c.Set(ctxUserID, int64(7)) },
			}
			router := gin.New()
			server.Register(router)
			for _, tc := range []struct {
				name         string
				status, code int
			}{{name + "!", http.StatusBadRequest, 40000}, {name, http.StatusOK, 200}} {
				body := strings.NewReader(`{"device_id":"fixture","device_name":"` + tc.name + `"}`)
				req := httptest.NewRequest(http.MethodPut, "/v1/user/device/name", body)
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				var response struct {
					Code int `json:"code"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if w.Code != tc.status || response.Code != tc.code {
					t.Fatalf("%q: HTTP %d, code %d", tc.name, w.Code, response.Code)
				}
				if tc.status == http.StatusBadRequest && len(names.writes) != 0 {
					t.Fatalf("overlong name written: %q", names.writes)
				}
			}
			if len(names.writes) != 1 || names.writes[0] != name {
				t.Fatalf("writes = %q, want exactly %q", names.writes, name)
			}
		})
	}
}

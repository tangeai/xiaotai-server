package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"thing-connect/internal/model"
	"thing-connect/internal/tirtcapi"
)

func TestOwnedRolePluginNames(t *testing.T) {
	const cloudRoles = "/ai/aigcrtc/roles/"
	const cloudPlugins = "/ai/aigcrtc/device/plugins"
	var ids []string
	var items []tirtcapi.DevicePlugin
	for i := 0; i < 13; i++ {
		id := fmt.Sprintf("bound-%02d", i)
		ids = append(ids, id)
		items = append(items, tirtcapi.DevicePlugin{ID: id, AppID: "fixture", Name: "同名插件", Action: "same-action"})
	}
	items = append(items,
		tirtcapi.DevicePlugin{ID: "private", Name: "另一个账号的插件"},
		tirtcapi.DevicePlugin{ID: "foreign", AppID: "other-app", Name: "其他应用插件"},
		tirtcapi.DevicePlugin{ID: "unbound", Name: "未绑定的插件"},
	)
	bindings := append(slices.Clone(ids), "bound-00", "missing", "private", "foreign", "ungranted")
	var catalogReads atomic.Int32
	var unavailable atomic.Bool
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case cloudRoles + "custom":
			data = &tirtcapi.Role{ID: "custom", AgentConfig: &tirtcapi.AgentConfig{DevicePlugins: bindings}}
		case cloudRoles + "default":
			data = &tirtcapi.Role{ID: "default", AgentConfig: &tirtcapi.AgentConfig{DevicePlugins: append(slices.Clone(ids), "missing", "private", "foreign")}}
		case cloudPlugins:
			catalogReads.Add(1)
			if unavailable.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			data = map[string]any{"items": items}
		default:
			t.Errorf("unexpected cloud request: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": data})
	}))
	defer cloud.Close()
	resourceStore := &mockUserResourceStore{rows: map[string][]model.UserResource{
		"2:device_plugin": {{UserID: 2, Type: model.ResourceTypeDevicePlugin, ResourceID: "private"}},
	}}
	api := tirtcapi.NewAgentAPIClient(tirtcapi.AgentAPIConfig{BaseURL: cloud.URL, AppID: "fixture"}, cloud.Client())
	router := setupTestRouter(&AgentHandler{
		agentAPI: api, defaultRoleID: "default", userResourceStore: resourceStore,
		userRoleStore: &mockUserRoleStore{roles: map[int64][]string{1: {"custom"}}},
	})
	for _, failing := range []bool{false, true} {
		unavailable.Store(failing)
		w := doRequest(router, http.MethodGet, "/v1/ai/roles/custom", "", makeToken(1))
		var response struct{ Data roleWithPluginRefs }
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &response) != nil {
			t.Fatalf("role detail: %d %s", w.Code, w.Body.String())
		}
		if !slices.Equal(response.Data.AgentConfig.DevicePlugins, bindings) {
			t.Fatalf("metadata lookup changed role bindings: %v", response.Data.AgentConfig.DevicePlugins)
		}
		refs := response.Data.DevicePluginRefs
		if len(refs) != 15 {
			t.Fatalf("expected 13 named bindings and 2 unresolved refs: %#v", refs)
		}
		for i, id := range append(slices.Clone(ids), "missing", "foreign") {
			want := ""
			if i < len(ids) && !failing {
				want = "同名插件"
			}
			if refs[i].ID != id || refs[i].Name != want {
				t.Fatalf("binding %s metadata: %#v", id, refs[i])
			}
		}
	}
	for _, check := range []struct {
		url    string
		user   int64
		status int
	}{
		{"/v1/ai/plugins", 1, http.StatusOK},
		{"/v1/ai/plugins/bound-00", 1, http.StatusForbidden},
		{"/v1/ai/roles/custom", 2, http.StatusForbidden},
	} {
		w := doRequest(router, http.MethodGet, check.url, "", makeToken(check.user))
		if w.Code != check.status || strings.Contains(w.Body.String(), "bound-00") {
			t.Fatalf("role display metadata changed access to %s: %d %s", check.url, w.Code, w.Body.String())
		}
	}
	if catalogReads.Load() != 2 {
		t.Fatalf("expected one cloud catalog read per authorized role read, got %d", catalogReads.Load())
	}
}

func TestDefaultRolePluginNames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/roles/default-role"):
			io.WriteString(w, `{"code":200,"data":{"id":"default-role","agent_config":{"device_plugins":["linked","missing","linked"]}}}`)
		case strings.HasSuffix(r.URL.Path, "/linked"):
			io.WriteString(w, `{"code":200,"data":{"id":"linked","name":"设备呼叫","action":"call","description":"private detail"}}`)
		case strings.HasSuffix(r.URL.Path, "/missing"):
			w.WriteHeader(404)
			io.WriteString(w, `{"code":404}`)
		default:
			t.Errorf("unexpected cloud request: %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	client := tirtcapi.NewAgentAPIClient(tirtcapi.AgentAPIConfig{BaseURL: srv.URL}, srv.Client())
	router := setupTestRouter(&AgentHandler{agentAPI: client, defaultRoleID: "default-role", userResourceStore: &mockUserResourceStore{}})
	w := doRequest(router, "GET", "/v1/ai/roles/default", "", makeToken(1))
	var response struct {
		Data struct {
			ID   string              `json:"id"`
			Refs []model.ResourceRef `json:"device_plugin_refs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || response.Data.ID != "default-role" || len(response.Data.Refs) != 2 || response.Data.Refs[0].Name != "设备呼叫" || response.Data.Refs[1].ID != "missing" {
		t.Fatalf("expected names alongside the unchanged role, with missing ID retained: %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "private detail") {
		t.Fatal("plugin details leaked")
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		w = doRequest(router, method, "/v1/ai/plugins/linked", `{}`, makeToken(1))
		if w.Code != 403 {
			t.Fatalf("display names must not grant resource access: %s got %d", method, w.Code)
		}
	}
}

func TestPluginMissingCloudResource(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusOK} {
		for _, method := range []string{http.MethodGet, http.MethodDelete} {
			t.Run(http.StatusText(status)+"/"+method, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(status)
					_, _ = io.WriteString(w, `{"code":404,"msg":"not found"}`)
				}))
				defer srv.Close()
				store := &mockUserResourceStore{rows: map[string][]model.UserResource{
					"1:device_plugin": {{UserID: 1, Type: model.ResourceTypeDevicePlugin, ResourceID: "stale-plugin"}},
				}}
				client := tirtcapi.NewAgentAPIClient(tirtcapi.AgentAPIConfig{BaseURL: srv.URL}, srv.Client())
				router := setupTestRouter(&AgentHandler{agentAPI: client, userResourceStore: store})
				w := doRequest(router, method, "/v1/ai/plugins/stale-plugin", "", makeToken(1))
				result := parseJSON(t, w)
				if method == http.MethodGet {
					if w.Code != 404 || result.Code != 40400 || len(store.rows["1:device_plugin"]) != 1 {
						t.Fatalf("missing detail must be 404 without modifying ownership: HTTP=%d %s", w.Code, w.Body.String())
					}
				} else if w.Code != 200 || result.Code != 200 || len(store.rows["1:device_plugin"]) != 0 {
					t.Fatalf("deleting a missing cloud plugin must remove its local index: HTTP=%d %s", w.Code, w.Body.String())
				}
			})
		}
	}
}

func TestPluginDeletePreservesIndexOnUnconfirmedCloudFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"auth", 401, `{"code":401,"msg":"private auth details"}`},
		{"server", 500, `{"code":500,"msg":"private server details"}`},
		{"in_use", 400, `{"code":400,"msg":"plugin referenced by role"}`},
		{"gateway_404", 404, `<html>not found</html>`},
		{"mismatched_status", 500, `{"code":404,"msg":"not found"}`},
		{"malformed_success", 200, `broken JSON`},
		{"missing_success_code", 200, `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			store := &mockUserResourceStore{rows: map[string][]model.UserResource{
				"1:device_plugin": {{UserID: 1, Type: model.ResourceTypeDevicePlugin, ResourceID: "plugin-1"}},
			}}
			client := tirtcapi.NewAgentAPIClient(tirtcapi.AgentAPIConfig{BaseURL: srv.URL}, srv.Client())
			w := doRequest(setupTestRouter(&AgentHandler{agentAPI: client, userResourceStore: store}), http.MethodDelete, "/v1/ai/plugins/plugin-1", "", makeToken(1))
			if result := parseJSON(t, w); w.Code != 502 || result.Code != 50200 || len(store.rows["1:device_plugin"]) != 1 {
				t.Fatalf("unconfirmed deletion must retain local index: HTTP=%d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestPluginDeleteLocalFailureCanRetryAfterCloudDeletion(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			_, _ = io.WriteString(w, `{"code":200}`)
		} else {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":404,"msg":"not found"}`)
		}
	}))
	defer srv.Close()
	store := &mockUserResourceStore{removeErr: errors.New("database temporarily unavailable"), rows: map[string][]model.UserResource{
		"1:device_plugin": {{UserID: 1, Type: model.ResourceTypeDevicePlugin, ResourceID: "plugin-1"}},
	}}
	client := tirtcapi.NewAgentAPIClient(tirtcapi.AgentAPIConfig{BaseURL: srv.URL}, srv.Client())
	router := setupTestRouter(&AgentHandler{agentAPI: client, userResourceStore: store})
	w := doRequest(router, http.MethodDelete, "/v1/ai/plugins/plugin-1", "", makeToken(1))
	if w.Code != 500 || parseJSON(t, w).Code != 50000 || len(store.rows["1:device_plugin"]) != 1 {
		t.Fatalf("local failure must be retryable, not reported as success: HTTP=%d %s", w.Code, w.Body.String())
	}
	store.removeErr = nil
	w = doRequest(router, http.MethodDelete, "/v1/ai/plugins/plugin-1", "", makeToken(1))
	if w.Code != 200 || parseJSON(t, w).Code != 200 || len(store.rows["1:device_plugin"]) != 0 {
		t.Fatalf("retry must converge after cloud resource was already removed: HTTP=%d %s", w.Code, w.Body.String())
	}
}

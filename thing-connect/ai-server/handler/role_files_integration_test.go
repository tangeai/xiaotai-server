package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"thing-connect/internal/ai/rolefiles"
	"thing-connect/internal/model"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
	"thing-connect/internal/tirtcapi"
)

const sourceRoleFileConfig = `{
  "name":"角色文件验收","region":"sg01","avatar":"","parent_role_id":"file-parent",
  "agent_config":{"prompt":"自定义角色提示词","welcome_text":"","welcome_prompt":"生成一句欢迎语",
    "ali_rag":{"index_id":"file-kb"},"ali_memory":{"enable":true},"video":{"enable":false},
    "voiceprint":{"enable":false},"enable_emotion":false,"asr":{"hotwords":[]},"mcp_tools":["file-mcp","file-global"],
    "device_plugins":["file-plugin"]},
  "service_config":{"name":"自定义服务","type":"custom-compose","config":{
    "asr":{"provider":"custom","provider_params":{"api_key":"source-secret","language":"zh"}},
    "llm":{"provider":"custom","provider_params":{"model":"local-model","temperature":0}},
    "tts":{"provider":"ve-seed-tts-2","provider_params":{"model":"seed-tts-2.0","audio":{"voice_type":"voice","speech_rate":0,"pitch_rate":0}}}}},
  "user_params":{"description":"","role_type_custom":false,"role_type_revision":0,"custom":{"nested":[null,false,[],{},9007199254740993]}}
}`

func TestRoleFileRoundTripWithMySQL(t *testing.T) {
	db := testenv.OpenDBOrSkip(t, testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml"))
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	const owner int64 = 87121
	roleStore := mysql.NewUserRoleStore(db)
	resourceStore := mysql.NewUserResourceStore(db)
	ctx := context.Background()
	for _, id := range []string{"file-source", "file-parent"} {
		id := id
		if err := roleStore.AddUserRole(ctx, owner, id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = roleStore.RemoveUserRole(ctx, owner, id) })
	}
	if err := roleStore.RemoveUserRole(ctx, owner, "file-copy"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = roleStore.RemoveUserRole(ctx, owner, "file-copy") })
	bindings := mysql.NewRoleBindingStore(db)
	if err := bindings.SetDeviceRole(ctx, "source-device", "file-source", owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bindings.DeleteDeviceRole(ctx, "source-device") })
	for kind, id := range map[string]string{model.ResourceTypeMCP: "file-mcp", model.ResourceTypeDevicePlugin: "file-plugin", model.ResourceTypeKB: "file-kb"} {
		kind, id := kind, id
		if err := resourceStore.Add(ctx, owner, kind, id, id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resourceStore.Remove(ctx, owner, kind, id) })
	}

	records := map[string]json.RawMessage{
		"/ai/aigcrtc/roles/file-source": json.RawMessage(`{"id":"file-source","app_id":"cloud-account","user_id":"cloud-user",
			"created_at":"yesterday","device_id":"source-device","session_id":"source-session","memory_records":["saved-memory"],` + strings.TrimPrefix(sourceRoleFileConfig, "{")),
		"/ai/aigcrtc/roles/file-parent":          json.RawMessage(`{"id":"file-parent","name":"父角色"}`),
		"/ai/aigcrtc/app-mcp/tools/file-mcp":     json.RawMessage(`{"id":"file-mcp","enabled":false,"config":{"name":"工具","enable":false,"url":"https://example.test/mcp","type":"streamableHttp","description":"","authentication":{"type":"BearerToken","bearer_token":"mcp-secret"}}}`),
		"/ai/aigcrtc/mcp/tools/file-global":      json.RawMessage(`{"id":"file-global","name":"全局工具"}`),
		"/ai/aigcrtc/device/plugins/file-plugin": json.RawMessage(`{"id":"file-plugin","name":"灯","description":"","action":"set_light","input_params":[{"name":"value","type":"integer","required":false,"default_value":"0","enum":[]}],"return_params":[]}`),
		"/ai/aigcrtc/knowledge/indexes/file-kb":  json.RawMessage(`{"index_id":"file-kb","name":"知识库","description":"","document_ids":["file-document"]}`),
	}
	const copyPath = "/ai/aigcrtc/roles/file-copy"
	var created, deleted, updates int
	updateStatus := http.StatusOK
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			if data := records[r.URL.Path]; data != nil {
				_, _ = fmt.Fprintf(w, `{"code":200,"data":%s}`, data)
				return
			}
			http.NotFound(w, r)
		case http.MethodPost:
			if r.URL.Path != "/ai/aigcrtc/roles" {
				t.Error("unexpected create path", r.URL.Path)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			created++
			records[copyPath] = json.RawMessage(body)
			_, _ = io.WriteString(w, `{"code":200,"data":{"id":"file-copy"}}`)
		case http.MethodPut:
			if r.URL.Path != copyPath {
				t.Error("editor wrote to the source role")
			}
			updates++
			if updateStatus != http.StatusOK {
				w.WriteHeader(updateStatus)
				_, _ = io.WriteString(w, `{"msg":"private upstream response"}`)
				return
			}
			records[r.URL.Path], _ = io.ReadAll(r.Body)
			_, _ = io.WriteString(w, `{"code":200,"data":null}`)
		case http.MethodDelete:
			deleted++
			delete(records, r.URL.Path)
			_, _ = io.WriteString(w, `{"code":200}`)
		default:
			t.Error("unexpected method", r.Method)
		}
	}))
	t.Cleanup(cloud.Close)
	client := tirtcapi.NewAgentAPIClient(tirtcapi.AgentAPIConfig{BaseURL: cloud.URL, AppID: "fixture"}, cloud.Client())
	h := NewAgentHandler(client, bindings, roleStore, resourceStore, "file-default", "", nil, nil)
	ownership := mysql.NewRoleLifecycleStore(db)
	h.SetRoleFileStore(ownership)
	router := setupTestRouter(h)
	token := makeToken(owner)
	export := func(id string) string {
		t.Helper()
		result := doRequest(router, http.MethodGet, "/v1/ai/roles/"+id+"/export", "", token)
		var envelope struct {
			Data struct{ Document string }
		}
		if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &envelope) != nil || envelope.Data.Document == "" {
			t.Fatalf("export failed with HTTP %d: %s", result.Code, result.Body.String())
		}
		return envelope.Data.Document
	}
	if result := doRequest(router, http.MethodGet, "/v1/ai/roles/file-source/export", "", makeToken(owner+1)); result.Code != http.StatusForbidden {
		t.Fatal("another account could export the source", result.Code)
	}
	if result := doRequest(router, http.MethodGet, "/v1/ai/roles/file-source/export", "", ""); result.Code != http.StatusUnauthorized {
		t.Fatal("export accepted an unauthenticated request", result.Code)
	}
	original := export("file-source")
	for _, private := range []string{"source-secret", "mcp-secret", "cloud-account", "cloud-user", "source-device", "source-session", "saved-memory", "yesterday"} {
		if strings.Contains(original, private) {
			t.Fatal("file contains a private value")
		}
	}
	for _, expected := range []string{`"enabled": false`, `"enable": true`, `"default_value": "0"`, `"hotwords": []`, `9007199254740993`, `"voiceprint"`, `"file-document"`} {
		if !strings.Contains(original, expected) {
			t.Fatal("file omitted", expected)
		}
	}
	importPayload := func(credentials map[string]string) string {
		payload, err := json.Marshal(map[string]any{"document": original, "credentials": credentials})
		if err != nil {
			t.Fatal(err)
		}
		return string(payload)
	}
	credentials := map[string]string{"/service_config/config/asr/provider_params/api_key": "target-secret"}
	importPath := "/v1/ai/roles/import"
	if bad := doRequest(router, http.MethodPost, importPath, importPayload(nil), token); bad.Code != http.StatusBadRequest || created != 0 {
		t.Fatal("creation happened without required credentials", bad.Code)
	}
	if bad := doRequest(router, http.MethodPost, importPath, importPayload(credentials), makeToken(owner+1)); bad.Code != http.StatusBadRequest || created != 0 {
		t.Fatal("creation happened with another account's resources", bad.Code)
	}
	pluginPath := "/ai/aigcrtc/device/plugins/file-plugin"
	plugin := records[pluginPath]
	records[pluginPath] = json.RawMessage(`{"id":"file-plugin","name":"灯","action":"changed"}`)
	if bad := doRequest(router, http.MethodPost, importPath, importPayload(credentials), token); bad.Code != http.StatusBadRequest || created != 0 {
		t.Fatal("creation happened with changed plugin parameters", bad.Code)
	}
	records[pluginPath] = plugin

	h.SetRoleFileStore(failingRoleFileOwnership{ownership})
	failed := doRequest(router, http.MethodPost, importPath, importPayload(credentials), token)
	if failed.Code != http.StatusInternalServerError || deleted != 1 || records[copyPath] != nil {
		t.Fatal("failed registration left a cloud copy", failed.Code, deleted)
	}
	h.SetRoleFileStore(ownership)
	imported := doRequest(router, http.MethodPost, importPath, importPayload(credentials), token)
	if imported.Code != http.StatusOK || !strings.Contains(imported.Body.String(), `"id":"file-copy"`) || !strings.Contains(string(records[copyPath]), "target-secret") {
		t.Fatalf("import failed: HTTP %d %s", imported.Code, imported.Body.String())
	}
	if copied := export("file-copy"); copied != original {
		t.Fatal("round-trip role and resource configuration differs")
	}
	var bound int
	if err := db.Get(&bound, `SELECT COUNT(*) FROM ai_device_role WHERE role_id='file-copy'`); err != nil || bound != 0 {
		t.Fatal("imported role has a device binding", bound, err)
	}
	if active, err := bindings.GetDeviceRole(ctx, "source-device"); err != nil || active != "file-source" {
		t.Fatal("import changed the source device binding", active, err)
	}
	edit := strings.Replace(string(records[copyPath]), "自定义角色提示词", "仅副本的提示词", 1)
	result := doRequest(router, http.MethodPut, "/v1/ai/roles/file-copy", edit, token)
	if result.Code != http.StatusOK || !strings.Contains(export("file-copy"), "仅副本的提示词") || export("file-source") != original {
		t.Fatal("editing the copy did not isolate it from the source", result.Code)
	}

	overwritePath := "/v1/ai/roles/file-copy/import"
	preview := doRequest(router, http.MethodPost, overwritePath+"/preview", importPayload(credentials), token)
	createPreview := doRequest(router, http.MethodPost, importPath+"/preview", importPayload(credentials), token)
	if preview.Code != http.StatusOK || createPreview.Code != http.StatusOK || created != 2 || updates != 1 ||
		strings.Contains(preview.Body.String(), "target-secret") || !strings.Contains(export("file-copy"), "仅副本的提示词") {
		t.Fatal("preview wrote role settings or returned private values", preview.Code, createPreview.Code, created, updates)
	}
	for _, body := range [][]byte{preview.Body.Bytes(), createPreview.Body.Bytes()} {
		if !strings.Contains(string(body), `"device_plugin_refs":[{"id":"file-plugin","name":"灯"}]`) {
			t.Fatalf("preview omitted verified plugin name: %s", body)
		}
	}
	for _, tc := range []struct {
		path, body, jwt string
		status          int
	}{
		{overwritePath, importPayload(nil), token, http.StatusBadRequest},
		{overwritePath, importPayload(credentials), makeToken(owner + 1), http.StatusForbidden},
		{"/v1/ai/roles/file-default/import", importPayload(credentials), token, http.StatusForbidden},
	} {
		if bad := doRequest(router, http.MethodPut, tc.path, tc.body, tc.jwt); bad.Code != tc.status || updates != 1 {
			t.Fatalf("unauthorized or incomplete overwrite: HTTP %d, want %d; writes %d", bad.Code, tc.status, updates)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE ai_user_role SET deleting=1 WHERE user_id=? AND role_id=?`, owner, "file-copy"); err != nil {
		t.Fatal(err)
	}
	if lost := doRequest(router, http.MethodPut, overwritePath, importPayload(credentials), token); lost.Code != http.StatusConflict || updates != 1 {
		t.Fatal("deleting role accepted overwrite", lost.Code, updates)
	}
	if _, err := db.ExecContext(ctx, `UPDATE ai_user_role SET deleting=0 WHERE user_id=? AND role_id=?`, owner, "file-copy"); err != nil {
		t.Fatal(err)
	}
	noBindingChange := func() {
		t.Helper()
		if active, err := bindings.GetDeviceRole(ctx, "source-device"); err != nil || active != "file-source" {
			t.Fatal("file overwrite changed the device binding", active, err)
		}
	}
	for _, upstream := range []int{http.StatusBadRequest, http.StatusServiceUnavailable} {
		updateStatus = upstream
		failed := doRequest(router, http.MethodPut, overwritePath, importPayload(credentials), token)
		want := http.StatusBadRequest
		if upstream == http.StatusServiceUnavailable {
			want = http.StatusBadGateway
		}
		if failed.Code != want || strings.Contains(failed.Body.String(), "private upstream") || !strings.Contains(export("file-copy"), "仅副本的提示词") {
			t.Fatal("failed overwrite changed settings or exposed upstream response", failed.Code, want)
		}
		noBindingChange()
	}
	updateStatus = http.StatusOK
	editedFile := strings.Replace(original, `"region": "sg01",`, "", 1)
	if editedFile == original {
		t.Fatal("fixture did not contain a region")
	}
	apply, err := json.Marshal(map[string]any{
		"document": editedFile, "credentials": credentials,
		"edits": []rolefiles.Edit{{Path: []string{"name"}, Value: json.RawMessage(`"核对后保存的名字"`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved := doRequest(router, http.MethodPut, overwritePath, string(apply), token)
	if saved.Code != http.StatusOK || updates != 4 {
		t.Fatalf("overwrite did not make exactly one successful write: HTTP %d, writes %d", saved.Code, updates)
	}
	if got := export("file-copy"); !strings.Contains(got, "核对后保存的名字") || !strings.Contains(got, `"region": "sg01"`) || !strings.Contains(got, "9007199254740993") {
		t.Fatal("overwrite lost the final edit, existing region or precise JSON value")
	}
	if export("file-source") != original {
		t.Fatal("overwriting the copy changed the source")
	}
	noBindingChange()
}

func TestDefaultRoleFileRoundTripWithMySQL(t *testing.T) {
	db := testenv.OpenDBOrSkip(t, testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml"))
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	const user int64 = 87122
	const roleID, copyID, kbCopyID = "preset-file-source", "preset-file-copy", "preset-file-kb-copy"
	const cloudRoles = "/ai/aigcrtc/roles"
	original := json.RawMessage(`{"id":"preset-file-source","app_id":"cloud-only","name":"预设角色","region":"cn01",
	  "avatar":"https://example.test/path/avatar-secret","agent_config":{"prompt":"原始设定","ali_memory":{"enable":true},"video":{"enable":false},
	    "ali_rag":{"index_id":"preset-kb"},"asr":{"hotwords":["设备"],"extra":"asr-secret"},
	    "mcp_tools":["preset-global","preset-app"],"device_plugins":["preset-plugin"]},
	  "service_config":{"name":"语音服务","type":"custom-compose","config":{"llm":{"provider":"ali-llm","provider_params":{"model":"qwen3.5-flash","api_key":"preset-secret","endpoint":"unfamiliar://provider-secret","extra":{"v":"unknown-provider-secret"}}}}},
	  "user_params":{"description":"只读角色","extra":"opaque-user-secret"}}`)
	var copyConfig json.RawMessage
	var blockedPreview, resourceFailure, wrongApp, unlinked, danglingCopy, copyWithKnowledge atomic.Bool
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == cloudRoles+"/"+roleID:
			role := string(original)
			if unlinked.Load() {
				role = strings.Replace(role, `["preset-global","preset-app"]`, `["preset-global"]`, 1)
				role = strings.Replace(role, `"device_plugins":["preset-plugin"]`, `"device_plugins":[]`, 1)
			}
			_, _ = fmt.Fprintf(w, `{"code":200,"data":%s}`, role)
		case r.Method == http.MethodGet && r.URL.Path == "/ai/aigcrtc/app-mcp/tools/preset-global":
			http.NotFound(w, r)
		case r.Method == http.MethodGet && r.URL.Path == "/ai/aigcrtc/mcp/tools/preset-global":
			_, _ = io.WriteString(w, `{"code":200,"data":{"name":"公共工具"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/ai/aigcrtc/app-mcp/tools/preset-app":
			if blockedPreview.Load() {
				t.Error("preview or save read the unowned application MCP configuration")
			}
			if resourceFailure.Load() {
				_, _ = io.WriteString(w, `{"code":500,"msg":"upstream resource store is unavailable"}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":200,"data":{"enabled":true,"config":{"name":"应用工具","type":"sse","url":"https://example.test/sse/path-secret?ak=preset-url-secret&sk=another-secret","authentication":{"type":"BearerToken","bearer_token":"bearer-secret","extra":"auth-secret"},"future":"unknown-mcp-secret"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/ai/aigcrtc/knowledge/indexes/preset-kb":
			_, _ = io.WriteString(w, `{"code":200,"data":{"index_id":"preset-kb","name":"知识库","document_ids":["kb-doc-fixture"]}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/ai/aigcrtc/device/plugins/preset-plugin":
			if blockedPreview.Load() {
				t.Error("preview or save read a plugin owned by another account")
			}
			if wrongApp.Load() {
				_, _ = io.WriteString(w, `{"code":200,"data":{"app_id":"another-app","name":"设备插件","action":"switch"}}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":200,"data":{"name":"设备插件","action":"switch"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/ai/aigcrtc/device/plugins":
			_, _ = io.WriteString(w, `{"code":200,"data":{"items":[{"id":"preset-plugin","name":"设备插件","action":"switch"}]}}`)
		case r.Method == http.MethodGet && r.URL.Path == cloudRoles+"/"+copyID && copyConfig != nil:
			role := string(copyConfig)
			if danglingCopy.Load() {
				role = strings.Replace(role, `"mcp_tools":[`, `"mcp_tools":["deleted-mcp",`, 1)
			}
			_, _ = fmt.Fprintf(w, `{"code":200,"data":%s}`, role)
		case r.Method == http.MethodPost && r.URL.Path == cloudRoles:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			if copyWithKnowledge.Load() {
				if !strings.Contains(string(body), `"index_id":"preset-kb"`) {
					t.Error("authorized import removed the original knowledge index reference")
				}
				_, _ = fmt.Fprintf(w, `{"code":200,"data":{"id":%q}}`, kbCopyID)
				return
			}
			copyConfig = body
			_, _ = fmt.Fprintf(w, `{"code":200,"data":{"id":%q}}`, copyID)
		case r.Method == http.MethodPut && r.URL.Path == cloudRoles+"/"+copyID:
			_, _ = io.WriteString(w, `{"code":200}`)
		default:
			t.Errorf("unexpected cloud request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(cloud.Close)
	client := tirtcapi.NewAgentAPIClient(tirtcapi.AgentAPIConfig{BaseURL: cloud.URL, AppID: "fixture"}, cloud.Client())
	roleStore := mysql.NewUserRoleStore(db)
	ctx := context.Background()
	t.Cleanup(func() {
		_ = roleStore.RemoveUserRole(ctx, user, roleID)
		_ = roleStore.RemoveUserRole(ctx, user, copyID)
		_ = roleStore.RemoveUserRole(ctx, user+1, kbCopyID)
	})
	resources := mysql.NewUserResourceStore(db)
	for kind, id := range map[string]string{model.ResourceTypeMCP: "preset-app", model.ResourceTypeDevicePlugin: "preset-plugin"} {
		kind, id := kind, id
		if err := resources.Remove(ctx, user, kind, id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resources.Remove(ctx, user+1, kind, id) })
	}
	t.Cleanup(func() { _ = resources.Remove(ctx, user+1, model.ResourceTypeKB, "preset-kb") })
	if err := resources.Add(ctx, user+1, model.ResourceTypeKB, "preset-kb", "知识库"); err != nil {
		t.Fatal(err)
	}
	h := NewAgentHandler(client, mysql.NewRoleBindingStore(db), roleStore, resources, "previous-default", "", nil, nil)
	h.SetRuntime(client, roleID, nil, nil)
	h.SetRoleFileStore(mysql.NewRoleLifecycleStore(db))
	router := setupTestRouter(h)
	token := makeToken(user)
	export := func(id string) string {
		t.Helper()
		result := doRequest(router, http.MethodGet, "/v1/ai/roles/"+id+"/export", "", token)
		var envelope struct {
			Data struct{ Document string }
		}
		if result.Code != http.StatusOK || result.Header().Get("Cache-Control") != "no-store" ||
			json.Unmarshal(result.Body.Bytes(), &envelope) != nil || envelope.Data.Document == "" {
			t.Fatalf("export failed with HTTP %d: %s", result.Code, result.Body.String())
		}
		return envelope.Data.Document
	}
	if detail := doRequest(router, http.MethodGet, "/v1/ai/roles/default", "", token); detail.Code != http.StatusOK ||
		!strings.Contains(detail.Body.String(), "qwen3.5-flash") || !strings.Contains(detail.Body.String(), roleID) ||
		strings.Contains(detail.Body.String(), "-secret") || strings.Contains(detail.Body.String(), "preset-kb") {
		t.Fatal("configured default role detail did not filter private configuration", detail.Code)
	}
	for _, check := range []struct {
		path, authorization string
		status              int
	}{
		{"/v1/ai/roles/" + roleID + "/export", "", http.StatusUnauthorized},
		{"/v1/ai/roles/previous-default/export", token, http.StatusForbidden},
	} {
		if result := doRequest(router, http.MethodGet, check.path, "", check.authorization); result.Code != check.status {
			t.Errorf("GET %s returned %d, want %d", check.path, result.Code, check.status)
		}
	}
	document := export(roleID)
	if strings.Contains(document, "-secret") || strings.Contains(document, "cloud-only") ||
		strings.Contains(document, "example.test") || strings.Contains(document, "preset-kb") ||
		!strings.Contains(document, "BearerToken") || !strings.Contains(document, "qwen3.5-flash") ||
		!strings.Contains(document, "/service_config/config/llm/provider_params/api_key") {
		t.Fatal("default role export did not filter credentials and metadata")
	}
	if result := doRequest(router, http.MethodGet, "/v1/ai/roles/"+roleID+"/export", "", makeToken(user+1)); result.Code != http.StatusOK ||
		!strings.Contains(result.Body.String(), "preset-kb") || !strings.Contains(result.Body.String(), "kb-doc-fixture") {
		t.Fatal("knowledge owner lost the authorized reference", result.Code)
	}
	for kind, id := range map[string]string{model.ResourceTypeMCP: "preset-app", model.ResourceTypeDevicePlugin: "preset-plugin"} {
		if err := resources.Add(ctx, user+1, kind, id, id); err != nil {
			t.Fatal(err)
		}
	}
	body, err := json.Marshal(map[string]any{
		"document": document, "credentials": map[string]string{"/service_config/config/llm/provider_params/api_key": "copy-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := doRequest(router, http.MethodGet, "/v1/ai/mcp/app-tools/preset-app", "", token); result.Code != http.StatusForbidden {
		t.Fatal("default export made the unfiltered app MCP detail accessible", result.Code)
	}
	for _, attachment := range []string{
		`"ali_rag":{"index_id":"preset-kb"}`,
		`"mcp_tools":["preset-app"]`,
		`"device_plugins":["preset-plugin"]`,
	} {
		payload := `{"name":"写入校验","service_config":{"name":"服务","type":"custom-compose"},"agent_config":{` + attachment + `}}`
		blocked := doRequest(router, http.MethodPost, "/v1/ai/roles", payload, token)
		if blocked.Code != http.StatusBadRequest || copyConfig != nil {
			t.Fatal("ordinary creation bypassed attachment authorization", blocked.Code)
		}
	}
	if result := doRequest(router, http.MethodGet, "/v1/ai/roles/"+roleID+"/plugins/preset-plugin", "", token); result.Code != http.StatusBadRequest {
		t.Fatal("another account's plugin must require an explicit sharing grant", result.Code)
	}
	if private := export(roleID); strings.Contains(private, "preset-app") || strings.Contains(private, "preset-plugin") {
		t.Fatal("default export included privately owned resources")
	}
	blockedPreview.Store(true)
	preview := doRequest(router, http.MethodPost, "/v1/ai/roles/import/preview", string(body), token)
	var previewEnvelope struct {
		Data struct {
			ResourceIssues []rolefiles.ResourceIssue  `json:"resource_issues"`
			Agent          map[string]json.RawMessage `json:"agent_config"`
		}
	}
	if preview.Code != http.StatusOK || json.Unmarshal(preview.Body.Bytes(), &previewEnvelope) != nil ||
		len(previewEnvelope.Data.ResourceIssues) != 2 ||
		string(previewEnvelope.Data.Agent["mcp_tools"]) != `["preset-global","preset-app"]` ||
		string(previewEnvelope.Data.Agent["device_plugins"]) != `["preset-plugin"]` ||
		strings.Contains(preview.Body.String(), "copy-secret") {
		t.Fatalf("blocked draft should retain associations and report both issues: HTTP %d", preview.Code)
	}
	if blocked := doRequest(router, http.MethodPost, "/v1/ai/roles/import", string(body), token); blocked.Code != http.StatusBadRequest || copyConfig != nil {
		t.Fatal("unavailable references should block creation", blocked.Code)
	}
	removal, err := json.Marshal(map[string]any{
		"document": document, "credentials": map[string]string{"/service_config/config/llm/provider_params/api_key": "copy-secret"},
		"remove_resources": []rolefiles.ResourceRef{{Kind: rolefiles.MCP, ID: "preset-app"}, {Kind: rolefiles.Plugin, ID: "preset-plugin"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	removed := doRequest(router, http.MethodPost, "/v1/ai/roles/import/preview", string(removal), token)
	if removed.Code != http.StatusOK || strings.Contains(removed.Body.String(), "resource_issues") ||
		strings.Contains(removed.Body.String(), "preset-app") || strings.Contains(removed.Body.String(), "preset-plugin") ||
		!strings.Contains(removed.Body.String(), "preset-global") || copyConfig != nil {
		t.Fatalf("explicit removal should keep available resources without writing: HTTP %d", removed.Code)
	}
	blockedPreview.Store(false)
	h.SetRuntime(client, roleID, nil, map[string][]model.ResourceRef{
		model.ResourceTypeMCP:          {{ID: "preset-app"}},
		model.ResourceTypeDevicePlugin: {{ID: "preset-plugin"}},
	})
	sharedTool := doRequest(router, http.MethodGet, "/v1/ai/mcp/app-tools/preset-app", "", token)
	if sharedTool.Code != http.StatusOK || strings.Contains(sharedTool.Body.String(), "-secret") ||
		!strings.Contains(sharedTool.Body.String(), "BearerToken") {
		t.Fatal("shared tool details exposed its connection credentials", sharedTool.Code)
	}
	ownerTool := doRequest(router, http.MethodGet, "/v1/ai/mcp/app-tools/preset-app", "", makeToken(user+1))
	if ownerTool.Code != http.StatusOK || !strings.Contains(ownerTool.Body.String(), "bearer-secret") {
		t.Fatal("owner lost the tool settings needed to manage it", ownerTool.Code)
	}
	unlinked.Store(true)
	if shared := doRequest(router, http.MethodPost, "/v1/ai/roles/import/preview", string(body), token); shared.Code != http.StatusOK ||
		strings.Contains(shared.Body.String(), "resource_issues") || copyConfig != nil {
		t.Fatal("explicit sharing should remain effective without a default role binding", shared.Code)
	}
	h.SetRuntime(client, roleID, nil, nil)
	for kind, id := range map[string]string{model.ResourceTypeMCP: "preset-app", model.ResourceTypeDevicePlugin: "preset-plugin"} {
		if err := resources.Remove(ctx, user+1, kind, id); err != nil {
			t.Fatal(err)
		}
	}
	if absent := doRequest(router, http.MethodPost, "/v1/ai/roles/import/preview", string(body), token); absent.Code != http.StatusOK ||
		!strings.Contains(absent.Body.String(), "resource_issues") || copyConfig != nil {
		t.Fatal("a file cannot restore authorization for detached resources", absent.Code)
	}
	unlinked.Store(false)
	if added := doRequest(router, http.MethodPost, "/v1/ai/roles/import/preview", string(body), token); added.Code != http.StatusOK ||
		strings.Contains(added.Body.String(), "resource_issues") || copyConfig != nil {
		t.Fatal("new default attachments should be effective on the next preview", added.Code)
	}
	unlinked.Store(true)
	if detached := doRequest(router, http.MethodPost, "/v1/ai/roles/import", string(body), token); detached.Code != http.StatusBadRequest || copyConfig != nil {
		t.Fatal("a successful preview cannot authorize a resource detached before save", detached.Code)
	}
	unlinked.Store(false)
	wrongApp.Store(true)
	if foreign := doRequest(router, http.MethodPost, "/v1/ai/roles/import", string(body), token); foreign.Code != http.StatusBadRequest || copyConfig != nil {
		t.Fatal("a resource scoped to a different application should block creation", foreign.Code)
	}
	wrongApp.Store(false)
	resourceFailure.Store(true)
	if failed := doRequest(router, http.MethodPost, "/v1/ai/roles/import/preview", string(body), token); failed.Code != http.StatusBadGateway ||
		strings.Contains(failed.Body.String(), "upstream resource store") {
		t.Fatal("a real upstream failure should be a redacted 502", failed.Code)
	}
	resourceFailure.Store(false)
	credentialsMissing, err := json.Marshal(map[string]any{"document": document})
	if err != nil {
		t.Fatal(err)
	}
	if missing := doRequest(router, http.MethodPost, "/v1/ai/roles/import/preview", string(credentialsMissing), token); missing.Code != http.StatusBadRequest ||
		!strings.Contains(missing.Body.String(), "重新填写") || copyConfig != nil {
		t.Fatal("required credentials must be provided before loading the draft", missing.Code)
	}
	result := doRequest(router, http.MethodPost, "/v1/ai/roles/import", string(body), token)
	if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), copyID) ||
		!strings.Contains(string(copyConfig), "copy-secret") || export(copyID) != document {
		t.Fatalf("imported role differs from the default role configuration: HTTP %d", result.Code)
	}
	if detail := doRequest(router, http.MethodGet, "/v1/ai/roles/"+copyID, "", token); detail.Code != http.StatusOK ||
		!strings.Contains(detail.Body.String(), `"device_plugin_refs":[{"id":"preset-plugin","name":"设备插件"}]`) {
		t.Fatalf("copy detail omitted plugin name: %s", detail.Body.String())
	}
	for _, check := range []struct {
		method, resource, payload string
		status                    int
	}{
		{http.MethodPut, "/" + copyID, string(copyConfig), http.StatusOK},
		{http.MethodPut, "/" + copyID, strings.Replace(string(copyConfig), `"ali_rag":null`, `"ali_rag":{"index_id":"preset-kb"}`, 1), http.StatusBadRequest},
	} {
		result := doRequest(router, check.method, "/v1/ai/roles"+check.resource, check.payload, token)
		if result.Code != check.status {
			t.Fatalf("ordinary update returned HTTP %d, want %d", result.Code, check.status)
		}
	}
	danglingCopy.Store(true)
	resourceFailure.Store(true)
	for _, id := range []string{roleID, copyID} {
		result := doRequest(router, http.MethodGet, "/v1/ai/roles/"+id+"/plugins/preset-plugin", "", token)
		if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), "switch") {
			t.Fatalf("plugin for %s was blocked by unrelated resources: HTTP %d", id, result.Code)
		}
	}
	if result := doRequest(router, http.MethodGet, "/v1/ai/roles/"+copyID+"/plugins/preset-plugin", "", makeToken(user+1)); result.Code != http.StatusForbidden {
		t.Fatal("another account could read private role plugin documentation", result.Code)
	}
	if result := doRequest(router, http.MethodGet, "/v1/ai/roles/"+copyID+"/plugins/unlinked", "", token); result.Code != http.StatusForbidden {
		t.Fatal("role plugin documentation allowed an unlinked plugin", result.Code)
	}
	danglingCopy.Store(false)
	resourceFailure.Store(false)
	ownerExport := doRequest(router, http.MethodGet, "/v1/ai/roles/"+roleID+"/export", "", makeToken(user+1))
	var kbFile struct{ Data struct{ Document string } }
	if ownerExport.Code != http.StatusOK || json.Unmarshal(ownerExport.Body.Bytes(), &kbFile) != nil {
		t.Fatal("cannot read the authorized owner export", ownerExport.Code)
	}
	kbBody, err := json.Marshal(map[string]any{
		"document": kbFile.Data.Document, "credentials": map[string]string{"/service_config/config/llm/provider_params/api_key": "copy-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result := doRequest(router, http.MethodPost, "/v1/ai/roles/import", string(kbBody), token); result.Code != http.StatusBadRequest {
		t.Fatal("private knowledge reference could be imported by a different user", result.Code)
	}
	copyWithKnowledge.Store(true)
	if result := doRequest(router, http.MethodPost, "/v1/ai/roles/import", string(kbBody), makeToken(user+1)); result.Code != http.StatusOK {
		t.Fatal("the knowledge owner could not create a copy", result.Code)
	}
	if exists, err := resources.Exists(ctx, user, model.ResourceTypeKB, "preset-kb"); err != nil || exists {
		t.Fatal("role copy modified knowledge ownership", err)
	}
	if result := doRequest(router, http.MethodGet, "/v1/ai/roles/"+copyID+"/export", "", makeToken(user+1)); result.Code != http.StatusForbidden {
		t.Fatal("another account could export the private copy", result.Code)
	}
	// Even a stale ownership row for the configured default cannot make it writable.
	if err := roleStore.AddUserRole(ctx, user, roleID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/ai/roles", "/v1/ai/roles/" + roleID} {
		result := doRequest(router, http.MethodGet, path, "", token)
		if result.Code != http.StatusOK || strings.Contains(result.Body.String(), "preset-secret") ||
			strings.Contains(result.Body.String(), "provider-secret") || strings.Contains(result.Body.String(), "avatar-secret") {
			t.Fatal("stale ownership exposed private default configuration", result.Code)
		}
	}
	for _, operation := range []struct{ method, suffix, payload string }{
		{http.MethodPut, "", string(original)},
		{http.MethodDelete, "", ""},
		{http.MethodPut, "/import", string(body)},
		{http.MethodPost, "/import/preview", string(body)},
	} {
		result := doRequest(router, operation.method, "/v1/ai/roles/"+roleID+operation.suffix, operation.payload, token)
		if result.Code != http.StatusForbidden || !strings.Contains(result.Body.String(), `"code":40300`) {
			t.Errorf("%s %s returned %d, want 403", operation.method, operation.suffix, result.Code)
		}
	}
	if export(roleID) != document {
		t.Fatal("original default role changed")
	}
}

type failingRoleFileOwnership struct{ rolefiles.Roles }

func (failingRoleFileOwnership) RegisterImportedRole(context.Context, int64, string) error {
	return errors.New("simulated SQL insert failure")
}

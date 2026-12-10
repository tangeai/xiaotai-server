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

type failingRoleFileOwnership struct{ rolefiles.Roles }

func (failingRoleFileOwnership) RegisterImportedRole(context.Context, int64, string) error {
	return errors.New("simulated SQL insert failure")
}

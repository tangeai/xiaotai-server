package handler

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"thing-connect/internal/ai"
	"thing-connect/internal/tirtcapi"
)

type cardAccess struct {
	ai.DeviceRoleSummaryStore
	rows  map[string]ai.DeviceRoleSelection
	reads int
}

func (s *cardAccess) DeviceRolesForViewer(_ context.Context, _ int64, _ []string) (map[string]ai.DeviceRoleSelection, error) {
	s.reads++
	out := map[string]ai.DeviceRoleSelection{}
	for k, v := range s.rows {
		out[k] = v
	}
	return out, nil
}

type cardAPI struct {
	*mockAgentAPI
	change func()
}

func (s cardAPI) GetRole(_ context.Context, id string) (*tirtcapi.Role, error) {
	if id == "slow" {
		return nil, context.DeadlineExceeded
	}
	s.change()
	return &tirtcapi.Role{ID: id, Name: "public", Avatar: "secret"}, nil
}

func TestRoleCards(t *testing.T) {
	for _, replace := range []bool{false, true} {
		store := &cardAccess{rows: map[string]ai.DeviceRoleSelection{
			"a": {BindingID: 1}, "b": {BindingID: 2, ShareID: 9}, "c": {BindingID: 3}, "d": {BindingID: 4, RoleID: "slow"}, "e": {BindingID: 5, ShareID: 8},
		}}
		h := &AgentHandler{roleSummary: ai.NewDeviceRoleSummary(store), defaultRoleID: "default"}
		calls := 0
		h.agentAPI = cardAPI{&mockAgentAPI{}, func() {
			calls++
			store.rows["b"] = ai.DeviceRoleSelection{BindingID: 2, ShareID: 10}
			store.rows["c"] = ai.DeviceRoleSelection{BindingID: 3, BindingRevision: 2}
			if replace {
				h.SetRuntime(&mockAgentAPI{}, "default", nil, nil)
			}
		}}
		r := setupTestRouter(h)
		req := httptest.NewRequest("POST", "/v1/ai/device-roles/summaries", strings.NewReader(`{"devices":[{"device_id":"a"},{"device_id":"b","share_id":"9"},{"device_id":"c"},{"device_id":"d"},{"device_id":"e"},{"device_id":"missing"}]}`))
		req.Header.Set("Authorization", "Bearer "+makeToken(1))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		want := `"data":[{"device_id":"a","role_name":"public"}]`
		if replace {
			want = `"data":[]`
		}
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) || calls != 1 || store.reads != 2 {
			t.Fatal(w.Code, w.Body.String(), calls, store.reads)
		}
	}
}

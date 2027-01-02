package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"thing-connect/internal/ai/conversations"
)

type historyStub struct {
	calls                 int
	err                   error
	user                  int64
	device, id, reference string
	page, size            int
}

func (h *historyStub) List(_ context.Context, u int64, d string, p, s int) (conversations.Page, error) {
	h.calls++
	h.user = u
	h.device = d
	h.page = p
	h.size = s
	return conversations.Page{Items: []conversations.Entry{}, Page: p, PageSize: s}, h.err
}
func (h *historyStub) Detail(_ context.Context, u int64, d, id, ref string) ([]conversations.Message, error) {
	h.calls++
	h.user = u
	h.device = d
	h.id = id
	h.reference = ref
	return []conversations.Message{}, h.err
}
func (h *historyStub) Delete(_ context.Context, u int64, d, id, ref string) error {
	h.calls++
	h.user = u
	h.device = d
	h.id = id
	h.reference = ref
	return h.err
}
func TestConversationRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &historyStub{}
	r := gin.New()
	RegisterConversations(r, "test-secret", h)
	// Use the same signing helper as existing user-facing AI routes.
	call := func(method, path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("X-Conversation-Reference", "signed-reference")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	if w := call("GET", "/v1/ai/device/device/conversations", ""); w.Code != 401 || h.calls != 0 {
		t.Fatal(w.Code)
	}
	if w := call("GET", "/v1/ai/device/device/conversations?page=bad", makeToken(1)); w.Code != 400 || h.calls != 0 {
		t.Fatal(w.Code)
	}
	if w := call("GET", "/v1/ai/device/device/conversations?page=2&page_size=20", makeToken(1)); w.Code != 200 || h.user != 1 || h.device != "device" || h.page != 2 || h.size != 20 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Body.String())
	}
	for _, method := range []string{"GET", "DELETE"} {
		w := call(method, "/v1/ai/device/device/conversations/record", makeToken(1))
		if w.Code != 200 || h.id != "record" || h.reference != "signed-reference" {
			t.Fatal(w.Body.String())
		}
	}
	for _, tc := range []struct {
		err    error
		status int
	}{
		{conversations.ErrForbidden, 403}, {conversations.ErrInvalid, 400}, {conversations.ErrNotFound, 404}, {conversations.ErrUpstream, 502}, {errors.New("private database password"), 500},
	} {
		h.err = tc.err
		w := call(http.MethodGet, "/v1/ai/device/device/conversations", makeToken(1))
		if w.Code != tc.status || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
}

type historyAccess struct {
	owner, guest int64
}

func (a *historyAccess) CanOperateDevice(_ context.Context, device string, user int64) (bool, error) {
	return device == "device" && (user == a.owner || user == a.guest), nil
}

func (a *historyAccess) IsDeviceOwner(_ context.Context, device string, user int64) (bool, error) {
	return device == "device" && user == a.owner, nil
}

type historyCloud struct{ deletes int }

func (*historyCloud) Scope() string { return "app" }
func (*historyCloud) ListConversations(context.Context, string, int, int) ([]conversations.Entry, error) {
	return []conversations.Entry{{DeviceID: "device", ID: "record"}}, nil
}
func (*historyCloud) ConversationDetail(context.Context, string) ([]conversations.Message, error) {
	return []conversations.Message{{Content: "message"}}, nil
}
func (c *historyCloud) DeleteConversation(context.Context, string) error { c.deletes++; return nil }

func TestConversationPermissions(t *testing.T) {
	const path = "/v1/ai/device/device/conversations"
	access := &historyAccess{owner: 1, guest: 2}
	cloud := &historyCloud{}
	r := gin.New()
	RegisterConversations(r, "test-secret", conversations.New(access, func() conversations.Cloud { return cloud }, "test-secret"))
	call := func(user int64, method, suffix, ref string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path+suffix, nil)
		req.Header.Set("Authorization", "Bearer "+makeToken(user))
		req.Header.Set("X-Conversation-Reference", ref)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var response struct {
			Code int
			Data json.RawMessage
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		wantCode := 200
		if want == http.StatusForbidden {
			wantCode = 40300
			if response.Data != nil {
				t.Fatalf("forbidden response includes data: %s", response.Data)
			}
		}
		if w.Code != want || response.Code != wantCode {
			t.Fatalf("user=%d %s %s got HTTP %d %s", user, method, path+suffix, w.Code, w.Body.String())
		}
		if method == "GET" && suffix == "" && want == 200 {
			var page conversations.Page
			if err := json.Unmarshal(response.Data, &page); err != nil || len(page.Items) != 1 || page.Items[0].Reference == "" {
				t.Fatalf("missing reference: %s", response.Data)
			}
			return page.Items[0].Reference
		}
		return ""
	}
	denied := func(user int64, ref string) {
		t.Helper()
		call(user, "GET", "", "", 403)
		call(user, "GET", "/record", ref, 403)
		call(user, "DELETE", "/record", ref, 403)
	}
	guestRef := call(2, "GET", "", "", 200)
	call(2, "GET", "/record", guestRef, 200)
	call(2, "DELETE", "/record", guestRef, 403)
	access.guest = 0
	denied(2, guestRef)
	ownerRef := call(1, "GET", "", "", 200)
	call(1, "GET", "/record", ownerRef, 200)
	call(1, "DELETE", "/record", ownerRef, 200)
	access.owner = 0
	denied(1, ownerRef)
	if cloud.deletes != 1 {
		t.Fatalf("cloud deletes = %d, want only the owner's request", cloud.deletes)
	}
}

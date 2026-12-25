package handler

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	r "thing-connect/internal/recognition"
)

type policyStore struct{ r.Store }

func (policyStore) CardPolicies(context.Context, int64, []string) (map[string]r.CardPolicy, error) {
	return map[string]r.CardPolicy{"a": {Enabled: false}, "b": {Share: 12, Enabled: true}, "c": {Share: 11, Enabled: true}}, nil
}
func TestCards(t *testing.T) {
	e := engine(r.New(policyStore{}, nil, r.DefaultConfig()))
	const body = `{"devices":[{"device_id":"a"},{"device_id":"b","share_id":"12"},{"device_id":"c","share_id":"10"},{"device_id":"missing"}]}`
	user := "Bearer " + token(t, jwt.MapClaims{"user_id": 1})
	for _, tc := range []struct {
		auth, body string
		status     int
	}{
		{user, body, 200}, {"", body, 401}, {"Bearer " + token(t, jwt.MapClaims{"device_id": "dev"}), body, 403},
		{user, `{"devices":[]}`, 400}, {user, `{"devices":[{"device_id":"a"},{"device_id":"a"}]}`, 400},
		{user, body + "{}", 400},
	} {
		req := httptest.NewRequest("POST", "/v1/recognition/devices/summaries", strings.NewReader(tc.body))
		req.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		e.ServeHTTP(w, req)
		if w.Code != tc.status || w.Code == 200 && !strings.Contains(w.Body.String(), `"data":[{"device_id":"a","enabled":false},{"device_id":"b","enabled":true}]`) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

package admin

import (
	"context"
	"errors"
	"testing"
)

type rolloutStore struct {
	OTACommandStore
	family string
	saved  bool
}

func (s *rolloutStore) ReleaseFamily(context.Context, string, int64) (string, error) {
	return s.family, nil
}
func (s *rolloutStore) SetStatus(context.Context, string, string, int64, AuditEvent) error {
	s.saved = true
	return nil
}

type rolloutFleet struct {
	ready bool
	err   error
	calls int
}

func (f *rolloutFleet) DeviceServersSupportOTAFamily(context.Context) (bool, error) {
	f.calls++
	return f.ready, f.err
}

func TestOTAPublishRolloutGate(t *testing.T) {
	for _, tc := range []struct {
		family, status string
		ready          bool
		err            error
		allowed        bool
		calls          int
	}{
		{"", "published", false, nil, true, 0}, {"repo", "offline", false, nil, true, 0},
		{"repo", "published", false, nil, false, 1}, {"repo", "canary", false, errors.New("unavailable"), false, 1}, {"repo", "canary", true, nil, true, 1},
	} {
		store := &rolloutStore{family: tc.family}
		fleet := &rolloutFleet{ready: tc.ready, err: tc.err}
		svc := OTAService{store: store, fleet: fleet}
		err := svc.Status(context.Background(), "release", tc.status, 1, BoardRequestMeta{Reason: "发布测试", Actor: AccessIdentity{UserID: 1}})
		if store.saved != tc.allowed || fleet.calls != tc.calls || (tc.allowed && err != nil) || (!tc.allowed && !errors.Is(err, ErrOTAFamilyRollout)) {
			t.Fatal(tc, store.saved, fleet.calls, err)
		}
	}
}

package handler

import (
	"context"
	"testing"
	"time"

	"thing-connect/internal/deviceprofile"
)

type failedProfileLookup struct {
	t     *testing.T
	calls int
}

func (l *failedProfileLookup) GetCallProfiles(ctx context.Context, ids []string) (map[string]*deviceprofile.CallProfiles, error) {
	l.calls++
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > time.Second || len(ids) != 2 {
		l.t.Fatal("expected one bounded batch")
	}
	return map[string]*deviceprofile.CallProfiles{"peer": {}}, context.DeadlineExceeded
}

func TestCallProfileLookupFallback(t *testing.T) {
	s := &Server{}
	failed := &failedProfileLookup{t: t}
	for _, lookup := range []CallProfileLookup{nil, failed} {
		s.SetCallProfiles(lookup)
		for _, ids := range [][]string{nil, {"peer", "other"}} {
			if got := s.lookupCallProfiles(context.Background(), ids); len(got) != 0 {
				t.Fatal(got)
			}
		}
	}
	if failed.calls != 1 {
		t.Fatalf("got %d lookups, want one batch", failed.calls)
	}
}

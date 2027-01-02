package cache

import (
	"context"
	"testing"
)

func TestUserRevocationsMissingClient(t *testing.T) {
	if _, err := (UserRevocations{}).Revoked(context.Background(), 7, 101); err == nil {
		t.Fatal("missing Redis client should return an error")
	}
}

func TestCheckRevocation(t *testing.T) {
	for _, tc := range []struct {
		name             string
		values           []any
		revoked, wantErr bool
	}{
		{"empty reply", nil, false, true},
		{"short reply", []any{nil}, false, true},
		{"short disabled reply", []any{"1"}, false, true},
		{"active", []any{nil, nil}, false, false},
		{"disabled", []any{"1", nil}, true, false},
		{"issued earlier", []any{nil, "102"}, true, false},
		{"issued at cutoff", []any{nil, "101"}, true, false},
		{"issued later", []any{nil, "100"}, false, false},
		{"bad cutoff", []any{nil, "invalid"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkRevocation(tc.values, 101)
			if (err != nil) != tc.wantErr || (!tc.wantErr && got != tc.revoked) {
				t.Fatalf("revoked=%v err=%v", got, err)
			}
		})
	}
}

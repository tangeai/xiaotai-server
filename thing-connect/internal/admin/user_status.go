package admin

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"thing-connect/internal/devicewatch"
)

type UserStatusStore interface {
	CommitUserStatus(ctx context.Context, id int64, expected, status int8, audit AuditEvent) ([]string, error)
}

type SessionRevoker interface {
	RevokeUserSessions(ctx context.Context, id, at int64, disabled bool) error
}

type UserStatusService struct {
	store    UserStatusStore
	sessions SessionRevoker
	revoker  devicewatch.RevokeEnqueuer
}

func NewUserStatusService(store UserStatusStore, sessions SessionRevoker, revoker devicewatch.RevokeEnqueuer) *UserStatusService {
	if store == nil || sessions == nil || revoker == nil {
		panic("user status requires store, session and watch revokers")
	}
	return &UserStatusService{store, sessions, revoker}
}

func (s *UserStatusService) Update(ctx context.Context, id int64, expected, status int8, audit AuditEvent) error {
	audit.Action, audit.Resource, audit.ResourceID = "user.status.write", "user", strconv.FormatInt(id, 10)
	audit.Before = fmt.Sprintf(`{"status":%d}`, expected)
	audit.After = fmt.Sprintf(`{"status":%d}`, status)
	devices, err := s.store.CommitUserStatus(ctx, id, expected, status, audit)
	if err != nil {
		return err
	}
	now := time.Now()
	effect, cancel := committedEffectContext(ctx)
	defer cancel()
	if err := s.sessions.RevokeUserSessions(effect, id, now.Unix(), status == 0); err != nil {
		slog.ErrorContext(effect, "session revocation failed after user status commit")
	}
	if status == 0 {
		seen := make(map[string]bool, len(devices))
		unique := devices[:0]
		for _, id := range devices {
			if !seen[id] {
				seen[id] = true
				unique = append(unique, id)
			}
		}
		devicewatch.RevokeAfterCommit(ctx, s.revoker, devicewatch.AccountDisabled, now, unique...)
	}
	return nil
}

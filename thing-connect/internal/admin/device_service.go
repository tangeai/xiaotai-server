package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalidDeviceCommand = errors.New("admin: invalid device command")

// Unbinder delegates the ownership check and device mutation to user-server.
type Unbinder interface {
	ForceUnbind(ctx context.Context, deviceID string, expectedUserID int64) (ForceUnbindResult, error)
}

type ForceUnbindInput struct {
	DeviceID       string
	ExpectedUserID int64
	Reason         string
	Actor          AccessIdentity
	RequestID      string
	Method         string
	Path           string
	ClientIP       string
	UserAgent      string
}

type ForceUnbindResult struct {
	DeviceID       string   `json:"device_id"`
	Unbound        bool     `json:"unbound"`
	CleanupTargets []string `json:"cleanup_targets"`
}

// DeviceService centralizes the force-unbind invariant and audit payload so
// the HTTP adapter only parses and renders the request.
type DeviceService struct {
	unbinder Unbinder
	audit    Auditor
}

func NewDeviceService(unbinder Unbinder, audit Auditor) *DeviceService {
	if unbinder == nil || audit == nil {
		panic("missing admin device dependency")
	}
	return &DeviceService{unbinder: unbinder, audit: audit}
}

func (s *DeviceService) ForceUnbind(ctx context.Context, input ForceUnbindInput) (ForceUnbindResult, error) {
	deviceID := strings.TrimSpace(input.DeviceID)
	reason := strings.TrimSpace(input.Reason)
	if deviceID == "" || utf8.RuneCountInString(deviceID) > 64 || input.ExpectedUserID <= 0 || input.Actor.UserID <= 0 || reason == "" {
		return ForceUnbindResult{}, ErrInvalidDeviceCommand
	}
	// Reject oversized audit fields before authorizing an irreversible remote change.
	roles := strings.Join(input.Actor.Roles, ",")
	if utf8.RuneCountInString(reason) > 512 || utf8.RuneCountInString(roles) > 1024 ||
		utf8.RuneCountInString(input.RequestID) > 64 || utf8.RuneCountInString(input.UserAgent) > 512 ||
		utf8.RuneCountInString(input.Path) > 255 {
		return ForceUnbindResult{}, ErrInvalidDeviceCommand
	}
	result, err := s.unbinder.ForceUnbind(ctx, deviceID, input.ExpectedUserID)
	if err != nil {
		return ForceUnbindResult{}, err
	}
	if !result.Unbound || result.DeviceID != deviceID || result.CleanupTargets == nil {
		return ForceUnbindResult{}, errors.New("user-server did not confirm the requested unbind")
	}

	// The remote transaction is committed. Finish the audit even if the
	// administrator disconnects after user-server has replied.
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	err = s.audit.Audit(auditCtx, AuditEvent{
		AdminUserID: input.Actor.UserID,
		RoleCodes:   roles,
		RequestID:   input.RequestID,
		Method:      input.Method,
		Path:        input.Path,
		HTTPStatus:  200,
		Action:      "device.unbind",
		Resource:    "device",
		ResourceID:  deviceID,
		Reason:      reason,
		Before:      fmt.Sprintf(`{"user_id":%d}`, input.ExpectedUserID),
		After:       `{"user_id":0}`,
		ClientIP:    input.ClientIP,
		UserAgent:   input.UserAgent,
		Success:     true,
	})
	if err != nil {
		slog.ErrorContext(auditCtx, "device unbound but audit failed", "device_id", deviceID, "request_id", input.RequestID, "err", err)
		return ForceUnbindResult{}, fmt.Errorf("audit device unbind: %w", err)
	}
	return result, nil
}

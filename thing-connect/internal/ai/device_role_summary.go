package ai

import (
	"context"
	"fmt"
)

var ErrRoleChoiceUnavailable = fmt.Errorf("%w: no selectable role for this device", ErrRoleForbidden)

// DeviceRoleSelection identifies which binding and access granted the current
// role selection. A new share for the same recipient has a different share ID.
type DeviceRoleSelection struct {
	BindingID       int64  `db:"binding_id"`
	BindingRevision int64  `db:"binding_revision"`
	ShareID         int64  `db:"share_id"`
	RoleID          string `db:"role_id"`
	UseDefault      bool   `db:"use_default"`
}

type DeviceRoleSummaryStore interface {
	DeviceRoleForViewer(context.Context, string, int64) (DeviceRoleSelection, error)
}

type DeviceRoleChoiceStore interface {
	DeviceRoleSummaryStore
	SetDeviceRoleChoice(context.Context, string, int64, DeviceRoleSelection, bool) error
}

type DeviceRoleSummary struct {
	store DeviceRoleSummaryStore
}

func NewDeviceRoleSummary(store DeviceRoleSummaryStore) *DeviceRoleSummary {
	return &DeviceRoleSummary{store: store}
}

func (s *DeviceRoleSummary) Name(ctx context.Context, device string, user int64, fallback string, readName func(context.Context, string) (string, error)) (string, error) {
	selection, err := s.store.DeviceRoleForViewer(ctx, device, user)
	if err != nil {
		return "", err
	}
	role := selection.RoleID
	if role == "" || selection.UseDefault {
		role = fallback
	}
	if role == "" {
		return "", nil
	}
	name, err := readName(ctx, role)
	if err != nil {
		return "", err
	}
	// Remote calls run outside SQL locks. Recheck the same access and role
	// before returning its name, including a revoke followed by a regrant.
	current, err := s.store.DeviceRoleForViewer(ctx, device, user)
	if err != nil {
		return "", err
	}
	if current != selection {
		return "", ErrRoleForbidden
	}
	return name, nil
}

type DeviceRoleChoices struct {
	Assigned     string `json:"assigned_name,omitempty"`
	Default      string `json:"default_name,omitempty"`
	UsingDefault bool   `json:"using_default"`
}

func (s *DeviceRoleSummary) Choices(ctx context.Context, device string, viewer int64, fallback string, readName func(context.Context, string) (string, error)) (DeviceRoleChoices, error) {
	var result DeviceRoleChoices
	selected, err := s.store.DeviceRoleForViewer(ctx, device, viewer)
	if err != nil {
		return result, err
	}
	if selected.ShareID == 0 {
		return result, ErrRoleForbidden
	}
	result.UsingDefault = selected.RoleID == "" || selected.UseDefault
	if selected.RoleID != "" {
		result.Assigned, err = readName(ctx, selected.RoleID)
		if err != nil {
			return result, err
		}
	}
	if fallback != "" && fallback != selected.RoleID {
		result.Default, err = readName(ctx, fallback)
		if err != nil {
			return result, err
		}
	}
	current, err := s.store.DeviceRoleForViewer(ctx, device, viewer)
	if err != nil {
		return result, err
	}
	if current != selected {
		return result, ErrRoleForbidden
	}
	return result, nil
}

func (s *DeviceRoleSummary) Choose(ctx context.Context, device string, viewer int64, fallback string, useDefault bool) error {
	selected, err := s.store.DeviceRoleForViewer(ctx, device, viewer)
	if err != nil {
		return err
	}
	if selected.ShareID == 0 || selected.RoleID == "" || fallback == "" || selected.RoleID == fallback {
		return ErrRoleChoiceUnavailable
	}
	writer, ok := s.store.(DeviceRoleChoiceStore)
	if !ok {
		return ErrRoleChoiceUnavailable
	}
	return writer.SetDeviceRoleChoice(ctx, device, viewer, selected, useDefault)
}

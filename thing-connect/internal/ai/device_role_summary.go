package ai

import "context"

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
	DeviceRolesForViewer(context.Context, int64, []string) (map[string]DeviceRoleSelection, error)
	DeviceRoleForViewer(context.Context, string, int64) (DeviceRoleSelection, error)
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
	return s.readCurrentName(ctx, device, user, selection, fallback, readName)
}

func (s *DeviceRoleSummary) readCurrentName(ctx context.Context, device string, user int64, selection DeviceRoleSelection, fallback string, readName func(context.Context, string) (string, error)) (string, error) {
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
	name, err := s.readCurrentName(ctx, device, viewer, selected, fallback, readName)
	if err != nil {
		return result, err
	}
	result.UsingDefault = selected.RoleID == "" || selected.UseDefault
	if result.UsingDefault {
		result.Default = name
	} else {
		result.Assigned = name
	}
	return result, nil
}

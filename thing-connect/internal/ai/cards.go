package ai

import (
	"context"

	"thing-connect/internal/devicecard"
)

type RoleCard struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"role_name"`
}

func (s *DeviceRoleSummary) Cards(ctx context.Context, user int64, devices []devicecard.Device, fallback string, readNames func(context.Context, []string) map[string]string, current func() bool) ([]RoleCard, error) {
	ids := devicecard.IDs(devices)
	before, err := s.store.DeviceRolesForViewer(ctx, user, ids)
	if err != nil {
		return nil, err
	}
	choices := map[string]string{}
	roles := []string{}
	seen := map[string]bool{}
	for _, d := range devices {
		selected, ok := before[d.ID]
		if !ok || !d.Matches(selected.ShareID) {
			continue
		}
		id := selected.RoleID
		if id == "" || selected.UseDefault {
			id = fallback
		}
		choices[d.ID] = id
		if id != "" && !seen[id] {
			roles = append(roles, id)
			seen[id] = true
		}
	}
	after := before
	var names map[string]string
	if len(roles) > 0 {
		names = readNames(ctx, roles)
		after, err = s.store.DeviceRolesForViewer(ctx, user, ids)
		if err != nil {
			return nil, err
		}
	}
	result := make([]RoleCard, 0, len(devices))
	if !current() {
		return result, nil
	}
	for _, d := range devices {
		id, ok := choices[d.ID]
		now, allowed := after[d.ID]
		if !ok || !allowed || now != before[d.ID] {
			continue
		}
		if id != "" && names[id] == "" {
			continue
		}
		result = append(result, RoleCard{d.ID, names[id]})
	}
	return result, nil
}

package rolefiles

import (
	"context"
	"strings"
	"time"

	"thing-connect/internal/ai"
)

// BoundPluginNames enriches bindings from an already authorized role read.
// Missing metadata never changes the role's ID array or grants resource access.
func (s *Service) BoundPluginNames(ctx context.Context, user int64, ids []string) []ai.PluginRef {
	refs := make([]ai.PluginRef, 0, len(ids))
	if len(ids) == 0 {
		return refs
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	bindings := s.defaultBindings(ctx)
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if !idPattern.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		ref := resourceKey{Plugin, id}
		allowed, err := s.canAccess(ctx, user, ref)
		if err == nil && !allowed {
			allowed, err = s.canReuseDefaultBinding(ctx, user, ref, bindings)
		}
		if err == nil && allowed {
			refs = append(refs, ai.PluginRef{ID: id})
		}
	}
	if len(refs) == 0 {
		return refs
	}
	names, err := s.cloud.ListDevicePluginNames(ctx)
	if err == nil {
		for i := range refs {
			refs[i].Name = strings.TrimSpace(names[refs[i].ID])
		}
	}
	return refs
}

package recognition

import (
	"context"

	"thing-connect/internal/devicecard"
)

type CardPolicy struct {
	Share   int64
	Enabled bool
}
type Card struct {
	DeviceID string `json:"device_id"`
	Enabled  bool   `json:"enabled"`
}

func (s *Service) Cards(ctx context.Context, a Actor, devices []devicecard.Device) ([]Card, error) {
	if a.UserID <= 0 || a.DeviceID != "" {
		return nil, ErrForbidden
	}
	policies, err := s.store.CardPolicies(ctx, a.UserID, devicecard.IDs(devices))
	if err != nil {
		return nil, err
	}
	result := make([]Card, 0, len(devices))
	for _, d := range devices {
		if p, ok := policies[d.ID]; ok && d.Matches(p.Share) {
			result = append(result, Card{d.ID, p.Enabled})
		}
	}
	return result, nil
}

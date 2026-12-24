package playercontrols

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
)

var ErrDenied = errors.New("仅设备主人可修改播放页控制配置")

type Store interface {
	Override(context.Context, string, int64) (json.RawMessage, error)
	ReplaceOwned(context.Context, string, int64, json.RawMessage) error
}
type Profiles interface {
	OptionalPublicSnapshot(context.Context, string) map[string]map[string]json.RawMessage
}
type Service struct {
	store    Store
	profiles Profiles
}

func New(store Store, p Profiles) *Service {
	if store == nil || p == nil {
		panic("player controls require storage and profiles")
	}
	return &Service{store, p}
}

type View struct {
	CanEdit       bool    `json:"can_edit"`
	HasOverride   bool    `json:"has_override"`
	Effective     Config  `json:"effective"`
	DeviceDefault *Config `json:"device_default,omitempty"`
}

func resolve(owner bool, device, override json.RawMessage) View {
	v := View{CanEdit: owner, HasOverride: len(override) > 0, Effective: Merge(device, override)}
	if owner {
		d := Merge(device, nil)
		v.DeviceDefault = &d
	}
	return v
}
func (s *Service) Watch(ctx context.Context, id string, revision int64, owner bool, device json.RawMessage) View {
	raw, err := s.store.Override(ctx, id, revision)
	if err != nil || len(raw) > 0 && ValidatePatch(raw) != nil {
		reason := "invalid_override"
		if err != nil {
			reason = "override_read_failed"
		}
		slog.WarnContext(ctx, "player controls unavailable", "device_id", id, "reason", reason)
		raw = nil
	}
	return resolve(owner, device, raw)
}
func (s *Service) Save(ctx context.Context, id string, user int64, raw json.RawMessage, reset bool) (View, error) {
	if reset == (raw != nil) || !reset && ValidatePatch(raw) != nil {
		return View{}, ErrInvalid
	}
	if err := s.store.ReplaceOwned(ctx, id, user, raw); err != nil {
		return View{}, err
	}
	return resolve(true, s.profiles.OptionalPublicSnapshot(ctx, id)["stream"]["controls"], raw), nil
}

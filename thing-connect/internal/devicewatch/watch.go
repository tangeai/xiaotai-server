// Package devicewatch authorizes requests for live viewing credentials.
package devicewatch

import (
	"context"
	"errors"
	"time"
)

const ConnectTokenTTL = 2 * time.Minute

var (
	ErrDenied  = errors.New("device watch access denied")
	ErrInvalid = errors.New("invalid device watch input")
)

type Credential struct {
	DeviceID        string
	IsOwner         bool
	BindingRevision int64
	DeviceName      string
	DeviceKey       string
}

type Store interface {
	Open(context.Context, string, int64) (Credential, error)
}

type Service struct {
	store      Store
	RecordOpen func(string, bool)
}

func New(store Store) *Service {
	if store == nil {
		panic("device watch requires an authorization store")
	}
	return &Service{store: store}
}

func (s *Service) Open(ctx context.Context, device string, actor int64) (Credential, error) {
	if device == "" || len(device) > 64 || actor <= 0 {
		return Credential{}, ErrInvalid
	}
	cred, err := s.store.Open(ctx, device, actor)
	if err == nil && s.RecordOpen != nil {
		s.RecordOpen(cred.DeviceID, cred.IsOwner)
	}
	return cred, err
}

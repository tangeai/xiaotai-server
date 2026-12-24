// Package devicewatch controls admission to and renewal of device watching sessions.
package devicewatch

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"time"
)

var (
	ErrDenied  = errors.New("device watch access denied")
	ErrInvalid = errors.New("invalid device watch input")
)

const (
	GrantTTL = time.Minute
	LeaseTTL = 6 * time.Second
)

type Credential struct {
	IsOwner         bool
	BindingRevision int64
	DeviceName      string
	DeviceKey       string
	Gated           bool
	Grant           string
}

type Lease struct {
	SessionID string `json:"session_id"`
	LeaseMs   int64  `json:"lease_ms"`
	Role      string `json:"role"`
	Talkback  bool   `json:"talkback"`
}

type Digest [sha256.Size]byte

type Store interface {
	Open(context.Context, string, int64, string, Digest, time.Duration) (Credential, error)
	Lease(context.Context, string, string, string, *Digest, time.Duration) (Lease, error)
	Finish(context.Context, string, string, string) error
	Prune(context.Context) error
}

type Service struct{ store Store }

func New(store Store) *Service {
	if store == nil {
		panic("device watch requires session storage")
	}
	return &Service{store: store}
}

func (s *Service) Open(ctx context.Context, device string, actor int64) (Credential, error) {
	if device == "" || len(device) > 64 || actor <= 0 {
		return Credential{}, ErrInvalid
	}
	var secret [32]byte
	var id [16]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Credential{}, err
	}
	if _, err := rand.Read(id[:]); err != nil {
		return Credential{}, err
	}
	credential, err := s.store.Open(ctx, device, actor, hex.EncodeToString(id[:]), sha256.Sum256(secret[:]), GrantTTL)
	if err != nil {
		return Credential{}, err
	}
	if credential.Gated {
		credential.Grant = base64.RawURLEncoding.EncodeToString(secret[:])
	}
	return credential, nil
}

func identifier(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (s *Service) Lease(ctx context.Context, device, connection, session, grant string) (Lease, error) {
	if !identifier(connection) || (session == "") == (grant == "") {
		return Lease{}, ErrInvalid
	}
	if session != "" {
		if !identifier(session) {
			return Lease{}, ErrInvalid
		}
		return s.store.Lease(ctx, device, connection, session, nil, LeaseTTL)
	}
	if len(grant) != base64.RawURLEncoding.EncodedLen(32) {
		return Lease{}, ErrInvalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(grant)
	if err != nil {
		return Lease{}, ErrInvalid
	}
	digest := Digest(sha256.Sum256(raw))
	return s.store.Lease(ctx, device, connection, "", &digest, LeaseTTL)
}

func (s *Service) Finish(ctx context.Context, device, connection, session string) error {
	if !identifier(connection) || session != "" && !identifier(session) {
		return ErrInvalid
	}
	return s.store.Finish(ctx, device, connection, session)
}

func (s *Service) RunRetention(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pruneCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.store.Prune(pruneCtx)
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "prune device watch sessions", "err", err)
			}
		}
	}
}

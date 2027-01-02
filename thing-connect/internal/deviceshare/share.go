// Package deviceshare controls access delegated by a device owner.
package deviceshare

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/devicewatch"
)

var (
	ErrForbidden           = errors.New("device sharing permission denied")
	ErrUnavailable         = errors.New("device invitation unavailable")
	ErrAlreadyShared       = errors.New("device already shared with this account")
	ErrPresenceUnavailable = errors.New("shared device presence unavailable")
)

// Repository keeps ownership, invitation consumption, and access changes atomic.
type Repository interface {
	CreateInvite(ctx context.Context, user int64, device string, digest Digest, seconds int64) (Invite, error)
	PreviewInvite(ctx context.Context, user int64, digest Digest) (Preview, error)
	ClaimInvite(ctx context.Context, user int64, digest Digest) (id int64, device string, claimed bool, err error)
	ManageDevice(ctx context.Context, owner int64, device string) ([]ManagedShare, error)
	CancelInvite(ctx context.Context, owner, id int64) error
	RevokeShare(ctx context.Context, owner, id int64) (string, error)
	LeaveShare(ctx context.Context, recipient, id int64) (string, error)
	ReceivedDevices(ctx context.Context, recipient int64) ([]Device, error)
}

type Presence interface {
	DeviceOnline(ctx context.Context, deviceIDs []string) (map[string]bool, error)
}

type Digest [sha256.Size]byte

type Invite struct {
	ID        int64  `json:"id,string"`
	ExpiresAt int64  `json:"expires_at"`
	Token     string `json:"token"`
}

type Preview struct {
	DeviceName string `json:"device_name" db:"device_name"`
	ExpiresAt  int64  `json:"expires_at" db:"expires_at"`
}

type ManagedShare struct {
	ID             int64  `json:"id,string" db:"id"`
	ExpiresAt      int64  `json:"expires_at" db:"expires_at"`
	Claimed        bool   `json:"claimed"`
	RecipientEmail string `json:"recipient_email,omitempty" db:"recipient_email"`
}

// Device exposes the fields used by shared device cards.
type Device struct {
	ShareID         int64                                 `json:"share_id,string" db:"id"`
	DeviceID        string                                `json:"device_id" db:"device_id"`
	DeviceName      string                                `json:"device_name" db:"device_name"`
	Online          bool                                  `json:"online"`
	Status          int                                   `json:"status"`
	WatchLease      bool                                  `json:"watch_lease_v1" db:"-"`
	RawProfile      *string                               `json:"-" db:"raw_profile"`
	Profiles        map[string]map[string]json.RawMessage `json:"profiles"`
	Hardware        *deviceprofile.Hardware               `json:"hardware,omitempty"`
	FirmwareFamily  *string                               `json:"firmware_family,omitempty"`
	FirmwareVersion *string                               `json:"firmware_version,omitempty"`
	BuildNumber     *uint32                               `json:"build_number,omitempty"`
}

type Service struct {
	RecordClaim func(string)
	repository  Repository
	revoker     devicewatch.RevokeEnqueuer
	presence    Presence
	ttlSeconds  atomic.Int64
}

func New(repository Repository, presence Presence, policy Policy, revoker devicewatch.RevokeEnqueuer) (*Service, error) {
	if repository == nil || presence == nil || revoker == nil {
		return nil, errors.New("device sharing requires a repository, presence reader and watch revoker")
	}
	s := &Service{revoker: revoker, repository: repository, presence: presence}
	if err := s.UpdatePolicy(policy); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) UpdatePolicy(policy Policy) error {
	if err := policy.Validate(); err != nil {
		return err
	}
	s.ttlSeconds.Store(int64(policy.InviteTTLMinutes) * 60)
	return nil
}

func (s *Service) CreateInvite(ctx context.Context, user int64, device string) (Invite, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Invite{}, fmt.Errorf("generate device invitation: %w", err)
	}
	invite, err := s.repository.CreateInvite(ctx, user, device, sha256.Sum256(secret[:]), s.ttlSeconds.Load())
	if err != nil {
		return Invite{}, err
	}
	invite.Token = base64.RawURLEncoding.EncodeToString(secret[:])
	return invite, nil
}

func tokenDigest(token string) (Digest, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return Digest{}, ErrUnavailable
	}
	secret, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return Digest{}, ErrUnavailable
	}
	return sha256.Sum256(secret), nil
}

func (s *Service) PreviewInvite(ctx context.Context, user int64, token string) (Preview, error) {
	digest, err := tokenDigest(token)
	if err != nil {
		return Preview{}, err
	}
	return s.repository.PreviewInvite(ctx, user, digest)
}

func (s *Service) ClaimInvite(ctx context.Context, user int64, token string) (int64, error) {
	digest, err := tokenDigest(token)
	if err != nil {
		return 0, err
	}
	id, device, claimed, err := s.repository.ClaimInvite(ctx, user, digest)
	if err == nil && claimed && s.RecordClaim != nil {
		s.RecordClaim(device)
	}
	return id, err
}

func (s *Service) ManageDevice(ctx context.Context, owner int64, device string) ([]ManagedShare, error) {
	return s.repository.ManageDevice(ctx, owner, device)
}

func (s *Service) CancelInvite(ctx context.Context, owner, id int64) error {
	return s.repository.CancelInvite(ctx, owner, id)
}

func (s *Service) RevokeShare(ctx context.Context, owner, id int64) error {
	device, err := s.repository.RevokeShare(ctx, owner, id)
	if err == nil {
		devicewatch.RevokeAfterCommit(ctx, s.revoker, devicewatch.ShareRevoked, time.Now(), device)
	}
	return err
}

func (s *Service) LeaveShare(ctx context.Context, recipient, id int64) error {
	device, err := s.repository.LeaveShare(ctx, recipient, id)
	if err == nil {
		devicewatch.RevokeAfterCommit(ctx, s.revoker, devicewatch.ShareLeft, time.Now(), device)
	}
	return err
}

func (s *Service) ReceivedDevices(ctx context.Context, user int64) ([]Device, error) {
	rows, err := s.repository.ReceivedDevices(ctx, user)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.DeviceID)
	}
	online, err := s.presence.DeviceOnline(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPresenceUnavailable, err)
	}
	for i := range rows {
		rows[i].Online = online[rows[i].DeviceID]
		rows[i].Status = 1
		rows[i].WatchLease = true // Older mini programs require this field to open the player.
		rows[i].Profiles = deviceprofile.Public(rows[i].RawProfile)
		metadata := deviceprofile.PublicMetadata(rows[i].RawProfile)
		rows[i].Hardware = metadata.Hardware
		rows[i].FirmwareFamily = metadata.FirmwareFamily
		rows[i].FirmwareVersion = metadata.FirmwareVersion
		rows[i].BuildNumber = metadata.BuildNumber
		rows[i].RawProfile = nil
	}
	return rows, nil
}

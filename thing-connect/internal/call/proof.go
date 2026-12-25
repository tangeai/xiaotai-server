package call

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

var ErrProofInvalid = errors.New("invalid call connection proof")
var ErrProofUnsupported = errors.New("the answering device does not support call connection proof")

const proofTTL = 45 * time.Second

type ProofStore interface {
	IssueConnectionProof(context.Context, string, string, string, string, time.Duration) error
	ClaimConnectionProof(context.Context, string, string, string, string) (string, error)
}

type ProofProfiles interface {
	PublicSnapshot(context.Context, string) (map[string]map[string]json.RawMessage, error)
}

type ConnectionProofs struct {
	store    ProofStore
	profiles ProofProfiles
}

func NewConnectionProofs(store ProofStore, profiles ProofProfiles) *ConnectionProofs {
	if store == nil || profiles == nil {
		panic("call connection proofs require storage and device profiles")
	}
	return &ConnectionProofs{store: store, profiles: profiles}
}

func (s *ConnectionProofs) Declared(ctx context.Context, caller string) (bool, error) {
	profiles, err := s.profiles.PublicSnapshot(ctx, caller)
	if err != nil {
		return false, err
	}
	var enabled bool
	_ = json.Unmarshal(profiles["call"]["connection_proof_v1"], &enabled)
	return enabled, nil
}

// Required preserves the creation-time requirement after profile replacement. Older rooms
// have no flag, so retain the answer-time check for those and new opt-ins.
func (s *ConnectionProofs) Required(ctx context.Context, room Room, offered bool) (bool, error) {
	enabled := room.ProofRequired
	if !enabled {
		var err error
		enabled, err = s.Declared(ctx, room.Caller)
		if err != nil {
			return false, err
		}
	}
	if enabled && !offered {
		return false, ErrProofUnsupported
	}
	return enabled, nil
}

func proofDigest(raw []byte) string {
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func (s *ConnectionProofs) Issue(ctx context.Context, room, caller, callee string) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	if err := s.store.IssueConnectionProof(ctx, room, caller, callee, proofDigest(raw[:]), proofTTL); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func (s *ConnectionProofs) Claim(ctx context.Context, room, caller, connection, grant string) (string, error) {
	if room == "" || len(room) > 64 || len(connection) != 32 || len(grant) != 43 {
		return "", ErrProofInvalid
	}
	decoded, err := hex.DecodeString(connection)
	if err != nil || hex.EncodeToString(decoded) != connection {
		return "", ErrProofInvalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(grant)
	if err != nil {
		return "", ErrProofInvalid
	}
	return s.store.ClaimConnectionProof(ctx, room, caller, connection, proofDigest(raw))
}

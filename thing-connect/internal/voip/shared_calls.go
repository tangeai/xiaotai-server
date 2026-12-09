package voip

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

type SharedCallAttempts interface {
	Save(context.Context, string, string) error
	Matches(context.Context, string, string) (bool, error)
	BindRoom(context.Context, string, string, string) (bool, error)
}

type SharedCalls struct {
	authorizations AuthorizationStore
	attempts       SharedCallAttempts
	rooms          SharedRoomStore
}

func NewSharedCalls(authorizations AuthorizationStore, attempts SharedCallAttempts, rooms SharedRoomStore) *SharedCalls {
	if authorizations == nil || attempts == nil || rooms == nil {
		panic("shared calls require authorization, ticket and room stores")
	}
	return &SharedCalls{authorizations: authorizations, attempts: attempts, rooms: rooms}
}

func NewCallID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func sharedCallAttempt(device, openid, app string, contact ActiveContact) string {
	value, _ := json.Marshal(struct {
		Device, OpenID, App string
		Share, Auth         int64
	}{device, openid, app, contact.ShareID, contact.ID})
	return string(value)
}

func (s *SharedCalls) RecordDeviceAttempt(ctx context.Context, id, device, openid, app string, contact ActiveContact) error {
	return s.attempts.Save(ctx, id, sharedCallAttempt(device, openid, app, contact))
}

func (s *SharedCalls) IssueMiniProgramTicket(ctx context.Context, device, openid, app string, user int64) (string, error) {
	grant, err := s.authorizations.GrantForUser(ctx, device, user)
	if err != nil {
		return "", err
	}
	if grant.ShareID == 0 {
		return "", ErrAuthorizationForbidden
	}
	contact, err := s.authorizations.FindActiveContact(ctx, device, openid, app)
	if errors.Is(err, sql.ErrNoRows) || err == nil && contact.ShareID != grant.ShareID {
		return "", ErrAuthorizationForbidden
	}
	if err != nil {
		return "", err
	}
	id, err := NewCallID()
	if err != nil {
		return "", err
	}
	return id, s.attempts.Save(ctx, id, "mini:"+sharedCallAttempt(device, openid, app, contact))
}

func (s *SharedCalls) AuthorizeRoom(ctx context.Context, device, openid, app, room, callID, from string, shared bool) error {
	if openid == "" || room == "" || len(room) > 128 {
		return ErrSharedCallUnavailable
	}
	contact, err := s.authorizations.FindActiveContact(ctx, device, openid, app)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSharedCallUnavailable
	}
	if err != nil {
		return err
	}
	if contact.ShareID == 0 {
		if shared {
			return ErrSharedCallUnavailable
		}
		return nil
	}
	if !shared || len(callID) != 32 {
		return ErrSharedCallUnavailable
	}
	expected := sharedCallAttempt(device, openid, app, contact)
	var matches bool
	switch from {
	case device:
		matches, err = s.attempts.Matches(ctx, callID, expected)
	case openid:
		matches, err = s.attempts.BindRoom(ctx, callID, "mini:"+expected, room)
	}
	if err != nil {
		return err
	}
	if !matches {
		return ErrSharedCallUnavailable
	}
	return s.rooms.TrackSharedRoom(ctx, SharedRoom{AppID: app, RoomID: room, DeviceID: device, OpenID: openid, ShareID: contact.ShareID}, contact.ID)
}

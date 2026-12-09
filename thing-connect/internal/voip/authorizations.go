package voip

import (
	"context"
	"errors"
	"time"
)

var ErrAuthorizationForbidden = errors.New("no device sharing authorization")
var ErrAuthorizationDeviceName = errors.New("authorization device name is not current")
var ErrAuthorizationIdentity = errors.New("WeChat identity belongs to another device authorization")
var ErrSharedCallUnavailable = errors.New("shared VoIP call authorization is no longer valid")

type DeviceGrant struct {
	Name    string `db:"device_name"`
	ShareID int64  `db:"share_id"`
}

type AuthorizationInput struct {
	DeviceID, OpenID, AppID, ModelID, DeviceName string
	UserID                                       int64
	Created                                      bool
}

type UserAuthorization struct {
	DeviceID             string `db:"device_id" json:"device_id"`
	Remark               string `db:"remark" json:"remark"`
	AuthorizedDeviceName string `db:"authorized_device_name" json:"authorized_device_name"`
	AuthStatus           string `db:"auth_status" json:"auth_status"`
}

type ActiveContact struct {
	ID        int64     `db:"id" json:"-"`
	OpenID    string    `db:"wx_open_id" json:"wx_open_id"`
	AppID     string    `db:"wx_app_id" json:"wx_app_id"`
	ModelID   string    `db:"wx_model_id" json:"wx_model_id"`
	Remark    string    `db:"remark" json:"remark"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	ShareID   int64     `db:"share_id" json:"-"`
}

type AuthorizationStore interface {
	GrantForUser(context.Context, string, int64) (DeviceGrant, error)
	SaveAuthorization(context.Context, AuthorizationInput) (bool, error)
	DeleteAuthorization(context.Context, string, string, string, int64) (bool, error)
	InvalidateAuthorization(context.Context, string, ActiveContact, string) error
	ListUserAuthorizations(context.Context, string, string, int64) ([]UserAuthorization, error)
	FindActiveContact(context.Context, string, string, string) (ActiveContact, error)
	ActiveContacts(context.Context, string) ([]ActiveContact, error)
}

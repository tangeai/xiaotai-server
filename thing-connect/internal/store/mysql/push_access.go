package mysql

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/jmoiron/sqlx"
	"thing-connect/internal/push"
)

// Preserve owner keys. Guest preferences, grants and references last for one
// accepted invitation, even if the same account later rejoins the device.
func pushScope(binding string, shareID int64) string {
	if shareID == 0 {
		return binding
	}
	return binding + ":share:" + strconv.FormatInt(shareID, 10)
}

func lockPushScope(ctx context.Context, tx *sqlx.Tx, user int64, device, kind string) (string, error) {
	b, err := lockPushDevice(ctx, tx, device)
	if errors.Is(err, sql.ErrNoRows) {
		return "", push.ErrForbidden
	}
	if err != nil {
		return "", err
	}
	if b.Owner == user && user > 0 {
		return b.Bind, nil
	}
	if kind != "alarm" || user <= 0 {
		return "", push.ErrForbidden
	}
	id, err := lockingDeviceShareID(ctx, tx, device, user)
	if err != nil {
		return "", err
	}
	if id == 0 {
		return "", push.ErrForbidden
	}
	return pushScope(b.Bind, id), nil
}

// d is the delivery. Check current access at claim, before each send and on
// reference read, independently of the subscription snapshot at admission.
const currentDeliveryAccess = `EXISTS (
 SELECT 1 FROM device_bind b WHERE b.device_id=d.device_id AND (
 (b.user_id=d.user_id AND d.bind_id=CONCAT(b.id,':',b.binding_revision))
 OR (d.event_type='alarm' AND EXISTS (
    SELECT 1 FROM device_shares sh
    JOIN users owner ON owner.id=sh.owner_id AND owner.status=1
    JOIN users guest ON guest.id=sh.claimed_by AND guest.status=1
    WHERE sh.binding_id=b.id AND sh.binding_revision=b.binding_revision
      AND sh.device_id=b.device_id AND sh.owner_id=b.user_id AND sh.claimed_by=d.user_id
      AND d.bind_id=CONCAT(b.id,':',b.binding_revision,':share:',sh.id)
 )))
)`

type pushAudience struct {
	User    int64
	ShareID int64
}

// The device is locked. Delayed alarms must predate neither the subscription's
// share nor its current binding. The subscription is rechecked under lock.
func alarmGuests(ctx context.Context, tx *sqlx.Tx, e push.Event, app, template string) ([]pushAudience, error) {
	if e.Kind != "alarm" || template == "" {
		return nil, nil
	}
	var guests []pushAudience
	err := tx.SelectContext(ctx, &guests, `SELECT s.claimed_by AS user,s.id AS shareid
 FROM device_shares s JOIN device_bind d ON `+currentShareBinding+`
 JOIN users owner ON owner.id=s.owner_id AND owner.status=1
 JOIN users guest ON guest.id=s.claimed_by AND guest.status=1
 JOIN push_recipient r ON r.user_id=s.claimed_by AND r.app_id=?
 JOIN push_subscription sub ON sub.generation=r.generation AND sub.granted AND sub.template_id=?
  AND sub.bind_id=CONCAT(d.id,':',d.binding_revision,':share:',s.id)
 WHERE d.device_id=? AND s.claimed_at<=? ORDER BY s.claimed_by FOR SHARE OF s`,
		app, template, e.Device, utcStamp(e.Occurred))
	return guests, err
}

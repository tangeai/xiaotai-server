package voip

import (
	"context"
	"log/slog"
	"time"

	"thing-connect/internal/queuehealth"
)

type SharedRoom struct {
	AppID    string `db:"wx_app_id"`
	RoomID   string `db:"room_id"`
	DeviceID string `db:"device_id"`
	OpenID   string `db:"wx_open_id"`
	ShareID  int64  `db:"share_id"`
}

type SharedRoomStore interface {
	TrackSharedRoom(context.Context, SharedRoom, int64) error
	RequestCancel(context.Context, SharedRoom) error
	ClaimRevokedRooms(context.Context) ([]SharedRoom, error)
	ConfirmEnded(context.Context, string, string, string) error
	RevokedContacts(context.Context) ([]ActiveContactUpdate, error)
	CompleteRevokedContact(context.Context, ActiveContactUpdate) error
	queuehealth.Source
}

type ActiveContactUpdate struct {
	ID       int64  `db:"id"`
	ShareID  int64  `db:"share_id"`
	DeviceID string `db:"device_id"`
}

type SharedRoomNotifier interface {
	CancelSharedRoom(context.Context, SharedRoom) error
	AuthChanged(context.Context, string) error
}

type SharedRoomRecovery struct {
	store    SharedRoomStore
	notifier SharedRoomNotifier
}

func NewSharedRoomRecovery(store SharedRoomStore, notifier SharedRoomNotifier) *SharedRoomRecovery {
	return &SharedRoomRecovery{store: store, notifier: notifier}
}

func (s *SharedRoomRecovery) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		s.step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *SharedRoomRecovery) step(ctx context.Context) {
	batch, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rooms, err := s.store.ClaimRevokedRooms(batch)
	if err != nil {
		slog.WarnContext(batch, "claim revoked VoIP rooms", "err", err)
	}
	for _, room := range rooms {
		// Broker acceptance does not prove that the firmware ended media. A
		// device acknowledgement is the only successful terminal transition.
		if err := s.notifier.CancelSharedRoom(batch, room); err != nil {
			slog.WarnContext(batch, "notify revoked VoIP room", "err", err)
		}
	}
	s.notifyContacts(batch)
}

// RunContacts keeps contact invalidation independent of the room scheduler.
func (s *SharedRoomRecovery) RunContacts(ctx context.Context) {
	runCancellationLoop(ctx, 2*time.Second, func(ctx context.Context) {
		batch, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		s.notifyContacts(batch)
	})
}

func (s *SharedRoomRecovery) notifyContacts(batch context.Context) {
	contacts, err := s.store.RevokedContacts(batch)
	if err != nil {
		slog.WarnContext(batch, "read revoked VoIP contacts", "err", err)
	}
	for _, contact := range contacts {
		if err := s.notifier.AuthChanged(batch, contact.DeviceID); err == nil {
			err = s.store.CompleteRevokedContact(batch, contact)
			if err != nil {
				slog.WarnContext(batch, "record revoked VoIP contact notification", "err", err)
			}
		}
	}
}

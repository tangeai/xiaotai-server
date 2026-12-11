package admin

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"thing-connect/internal/apiresp"
)

// VoipCancellationQueries exposes the operations view without granting Admin
// the ability to send notifications or confirm a room on a device's behalf.
type VoipCancellationQueries interface {
	ListVoipCancellations(context.Context, string, int, int) ([]VoipCancellation, int64, error)
}

type VoipCancellation struct {
	AppID        string     `db:"wx_app_id" json:"wx_app_id"`
	RoomID       string     `db:"room_id" json:"room_id"`
	DeviceID     string     `db:"device_id" json:"device_id"`
	Cause        string     `db:"cancel_cause" json:"cause"`
	State        string     `db:"state" json:"state"`
	Dispatches   int        `db:"dispatches" json:"dispatches"`
	PendingSince time.Time  `db:"cancel_pending_since" json:"pending_since"`
	LastOnlineAt *time.Time `db:"last_online_at" json:"last_online_at"`
	DeviceRxAt   *time.Time `db:"device_rx_at" json:"unlinked_ack_at"`
	UnverifiedAt *time.Time `db:"unverified_at" json:"unverified_at"`
	EndedAt      *time.Time `db:"ended_at" json:"ended_at"`
	ClosedAt     *time.Time `db:"tracking_closed_at" json:"tracking_closed_at"`
	PastReceipt  bool       `db:"past_receipt" json:"past_receipt"`
}

func (s *HTTPServer) listVoipCancellations(c *gin.Context) {
	cause := c.DefaultQuery("cause", "revoked")
	if cause != "revoked" && cause != "guest_hangup" {
		apiresp.BadParam(c, "请选择撤权或访客挂断")
		return
	}
	page, size := pageParams(c)
	if s.voipCancellations == nil {
		apiresp.Internal(c, "VoIP cancellation queries are unavailable")
		return
	}
	rows, total, err := s.voipCancellations.ListVoipCancellations(c.Request.Context(), cause, page, size)
	if err != nil {
		apiresp.Internal(c, err.Error())
		return
	}
	apiresp.OK(c, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}

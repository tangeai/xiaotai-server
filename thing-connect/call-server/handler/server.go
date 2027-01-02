package handler

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"thing-connect/internal/call"
	"thing-connect/internal/config"
	"thing-connect/internal/deviceauth"
	"thing-connect/internal/deviceprofile"
	"thing-connect/internal/store"
	"thing-connect/internal/userauth"
	"thing-connect/internal/voip"
)

// mqttBroker is the subset of *mqttc.Broker call-server depends on. Kept as a
// small local interface (rather than the concrete type) so tests can inject a
// fake without dialing a real MQTT broker.
type mqttBroker interface {
	IsOnline(ctx context.Context, clientID string) bool
	PublishContext(ctx context.Context, topic string, qos byte, payload any) error
}

type ContactNames interface {
	VisibleContactNames(context.Context, int64, string) (map[string]string, error)
}

type voipContactDirectory interface {
	ActiveContacts(context.Context, string) ([]voip.ActiveContact, error)
}

type contactDeviceAccess interface {
	CanOperateDevice(context.Context, string, int64) (bool, error)
	ActiveContactShare(context.Context, string, int64, int64, int64) (int64, error)
}

type CallProfileLookup interface {
	GetCallProfiles(context.Context, []string) (map[string]*deviceprofile.CallProfiles, error)
}

type Server struct {
	RecordUsage      func(string, string)
	RecordDeviceOnly func(string)
	callProfiles     CallProfileLookup
	contactAccess    contactDeviceAccess
	connectionProofs *call.ConnectionProofs
	voipContacts     voipContactDirectory
	cleanupContacts  call.ContactCleanup
	contactNames     ContactNames
	remarks          *voip.Remarks
	intercom         interface {
		Unbind(context.Context, string) error
	}
	mu     sync.RWMutex
	cfg    *config.Config
	db     *sqlx.DB
	rooms  *call.Service
	broker mqttBroker
	dev    store.DeviceStore
}

func (s *Server) UpdateRoomPolicy(p call.RoomPolicy) error { return s.rooms.UpdateRoomPolicy(p) }

func (s *Server) Config() *config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	copy := *s.cfg
	return &copy
}
func (s *Server) UpdateConfig(cfg *config.Config) { s.mu.Lock(); s.cfg = cfg; s.mu.Unlock() }

func NewServer(cfg *config.Config, db *sqlx.DB, rooms *call.Service, broker mqttBroker, dev store.DeviceStore, cleanupContacts call.ContactCleanup, voipContacts voipContactDirectory) *Server {
	if cleanupContacts == nil {
		panic("call server requires contact cleanup storage")
	}
	if voipContacts == nil {
		panic("call server requires the VoIP contact directory")
	}
	return &Server{cfg: cfg, db: db, cleanupContacts: cleanupContacts, rooms: rooms, broker: broker, dev: dev, voipContacts: voipContacts}
}

func (s *Server) SetCallProfiles(lookup CallProfileLookup) { s.callProfiles = lookup }

func (s *Server) lookupCallProfiles(ctx context.Context, ids []string) map[string]*deviceprofile.CallProfiles {
	if s.callProfiles == nil || len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	profiles, err := s.callProfiles.GetCallProfiles(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "call profile lookup failed", "count", len(ids), "error", err)
		return nil
	}
	return profiles
}

func (s *Server) SetRemarks(remarks *voip.Remarks) { s.remarks = remarks }

func (s *Server) Register(r *gin.Engine) {
	v1 := r.Group("/v1")

	callDev := v1.Group("/call", deviceauth.Middleware(s.Config().JWTSecret))
	callDev.POST("/device/info", s.postDeviceInfo)
	callDev.POST("/device/connection/claim", s.claimConnectionProof)
	callDev.POST("/request", s.postCallRequest)
	callDev.POST("/reject", s.postCallReject)
	callDev.POST("/hangup", s.postCallHangup) // 原 /v1/call/leave
	callDev.POST("/cancel", s.postCallCancel)
	callDev.GET("/room", s.getDeviceRoom) // NEW
	callDev.GET("/device/contacts", s.getDeviceContacts)
	callDev.GET("/device/contacts/pending", s.getDeviceContactsPending)
	callDev.POST("/device/contacts/request", s.postDeviceContactRequest)
	callDev.POST("/device/contacts/respond", s.postDeviceContactRespond)
	callDev.PUT("/device/contacts/remark", s.putDeviceContactRemark)
	callDev.DELETE("/device/contacts", s.deleteDeviceContact)

	callUser := v1.Group("/call/user", userauth.CallMiddleware(s.Config().JWTSecret))
	callUser.GET("/contacts", s.getUserContacts)
	callUser.GET("/contacts/pending", s.getUserContactsPending)
	callUser.POST("/contacts/request", s.postUserContactRequest)
	callUser.POST("/contacts/respond", s.postUserContactRespond)
	callUser.PUT("/contacts/remark", s.putUserContactRemark)
	callUser.DELETE("/contacts/:id", s.deleteUserContact)

	v1.POST("/call/internal/unbind", s.postInternalUnbind)
}

func (s *Server) SetIntercom(service interface {
	Unbind(context.Context, string) error
}) {
	s.intercom = service
}

func (s *Server) SetContactNames(names ContactNames) { s.contactNames = names }

func (s *Server) SetContactAccess(access contactDeviceAccess) { s.contactAccess = access }

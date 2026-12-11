package voip

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"thing-connect/internal/config"
	"thing-connect/internal/queuehealth"
)

const (
	ordinaryDispatchLimit = 3
	CancelMetricsPrefix   = "voip_share_cancel"
)

type CancelRoom struct {
	SharedRoom
	TrackingLeftMicros int64      `db:"tracking_left_micros"`
	PendingSince       time.Time  `db:"cancel_pending_since"`
	Lease              time.Time  `db:"cancel_due_at"`
	Dispatches         int        `db:"dispatches"`
	LastConnection     *time.Time `db:"last_dispatch_conn_at"`
	UnverifiedAt       *time.Time `db:"unverified_at"`
}

type CancelTarget struct {
	DeviceID        string     `db:"device_id"`
	LastConnection  *time.Time `db:"last_online_at"`
	BoardModel      string     `db:"board_model"`
	FirmwareVersion string     `db:"firmware_version"`
}

type CancelPresence struct {
	Online  bool
	Guarded bool
	Unknown bool
}

type CancelProgress struct {
	Delay       time.Duration
	State       string
	BrokerOK    bool
	UnlinkedACK bool
	Connection  *time.Time
	Unverified  bool
}

type CancelRoomCursor struct {
	AppID  string `db:"wx_app_id"`
	RoomID string `db:"room_id"`
}

// CancelSchedule owns the durable claim and conditional completion of work.
// Reconciliation and history use separate bounded queries from the hot path.
type CancelSchedule interface {
	queuehealth.Source
	ClaimCancellation(context.Context) ([]CancelRoom, error)
	CancellationTargets(context.Context, []string) (map[string]CancelTarget, error)
	FinishCancellation(context.Context, CancelRoom, CancelProgress) (bool, error)
	MaterializeCancellation(context.Context) error
	SweepCancellation(context.Context, CancelRoomCursor) (CancelRoomCursor, error)
	ExpireCancellation(context.Context) (int64, error)
	PruneCancellation(context.Context) (int64, error)
	CancellationRisk(context.Context) (map[string]int64, error)
}

type CancellationPresence interface {
	CancellationPresence(context.Context, []string) map[string]CancelPresence
}

type CancellationPublisher interface {
	PublishCancellation(context.Context, SharedRoom, bool) (unlinkedACK bool, err error)
}

type CancellationRecovery struct {
	store      CancelSchedule
	presence   CancellationPresence
	publisher  CancellationPublisher
	command    map[config.VoipCommandDevice]bool
	now        func() time.Time
	jitter     func(time.Duration) time.Duration
	mu         sync.Mutex
	failures   [3]time.Time
	lastFault  string
	totals     map[string]int64
	risk       atomic.Pointer[map[string]int64]
	maintained atomic.Int64
}

func NewCancellationRecovery(store CancelSchedule, presence CancellationPresence, publisher CancellationPublisher, policy config.VoipCancelPolicy) *CancellationRecovery {
	if store == nil || presence == nil || publisher == nil {
		panic("VoIP cancellation requires schedule, presence and publisher")
	}
	command := make(map[config.VoipCommandDevice]bool, len(policy.CommandDevices))
	for _, device := range policy.CommandDevices {
		command[device] = true
	}
	return &CancellationRecovery{
		store: store, presence: presence, publisher: publisher, command: command,
		now: time.Now, jitter: cancelJitter, totals: map[string]int64{},
	}
}

func cancelJitter(delay time.Duration) time.Duration {
	variance := delay / 5
	return delay - variance + time.Duration(rand.Int63n(int64(2*variance+1)))
}

func (s *CancellationRecovery) Run(ctx context.Context) {
	var workers sync.WaitGroup
	workers.Add(3)
	go func() {
		defer workers.Done()
		runCancellationLoop(ctx, 2*time.Second, s.dispatch)
	}()
	go func() {
		defer workers.Done()
		s.maintain(ctx)
	}()
	go func() {
		defer workers.Done()
		runCancellationLoop(ctx, 30*time.Second, s.sampleRisk)
	}()
	workers.Wait()
}

func runCancellationLoop(ctx context.Context, interval time.Duration, step func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *CancellationRecovery) dispatch(ctx context.Context) {
	batch, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	started := s.now()
	rooms, err := s.store.ClaimCancellation(batch)
	if err != nil {
		s.observe("database")
		slog.WarnContext(batch, "claim VoIP cancellation schedule", "err", err)
		return
	}
	if len(rooms) == 0 {
		s.recoverFault("database")
		return
	}
	devices := make([]string, 0, len(rooms))
	seen := make(map[string]bool, len(rooms))
	for _, room := range rooms {
		if !seen[room.DeviceID] {
			seen[room.DeviceID] = true
			devices = append(devices, room.DeviceID)
		}
	}
	targets, err := s.store.CancellationTargets(batch, devices)
	if err != nil {
		s.observe("database")
		slog.WarnContext(batch, "read VoIP cancellation targets", "err", err)
		return
	}
	presence := s.presence.CancellationPresence(batch, devices)
	slots := make(chan struct{}, 8)
	var workers sync.WaitGroup
	for _, room := range rooms {
		if batch.Err() != nil {
			break
		}
		slots <- struct{}{}
		workers.Add(1)
		go func(room CancelRoom) {
			defer workers.Done()
			defer func() { <-slots }()
			if batch.Err() != nil || s.now().Sub(started).Microseconds() >= room.TrackingLeftMicros {
				return
			}
			check, known := presence[room.DeviceID]
			check.Unknown = check.Unknown || !known
			progress := s.planDispatch(batch, room, targets[room.DeviceID], check)
			applied, err := s.store.FinishCancellation(batch, room, progress)
			if err != nil {
				s.observe("database")
				slog.WarnContext(batch, "save VoIP cancellation progress", "err", err)
			}
			if applied {
				s.countOutcome(progress)
			}
		}(room)
	}
	workers.Wait()
}

func (s *CancellationRecovery) planDispatch(ctx context.Context, room CancelRoom, target CancelTarget, presence CancelPresence) CancelProgress {
	if room.Dispatches >= ordinaryDispatchLimit && room.UnverifiedAt == nil {
		return CancelProgress{Delay: s.jitter(10 * time.Minute), State: "unverified", Unverified: true}
	}
	if presence.Unknown {
		s.observe("presence")
		return CancelProgress{Delay: s.jitter(30 * time.Second), State: "presence_unknown"}
	}
	if !presence.Online {
		s.recoverFault("presence")
		delay := 5 * time.Minute
		if room.Lease.Sub(room.PendingSince) < 10*time.Minute+30*time.Second {
			delay = time.Minute
		}
		return CancelProgress{Delay: s.jitter(delay), State: "waiting_online"}
	}
	if presence.Guarded {
		s.recoverFault("presence")
		return CancelProgress{Delay: 10 * time.Second, State: "guarded"}
	}
	if room.UnverifiedAt != nil && (target.LastConnection == nil ||
		room.LastConnection == nil || !target.LastConnection.After(*room.LastConnection)) {
		s.recoverFault("presence")
		// If no epoch was available for the previous dispatch, record the first
		// trustworthy epoch as a baseline; it cannot alone prove a reconnect.
		return CancelProgress{Delay: s.jitter(10 * time.Minute), State: "unverified", Connection: target.LastConnection}
	}
	model := config.VoipCommandDevice{BoardModel: target.BoardModel, FirmwareVersion: target.FirmwareVersion}
	ack, err := s.publisher.PublishCancellation(ctx, room.SharedRoom, s.command[model])
	if err != nil {
		s.observe("mqtt")
		slog.WarnContext(ctx, "publish VoIP cancellation", "err", err)
		return CancelProgress{Delay: s.jitter(30 * time.Second), State: "publish_failed"}
	}
	s.observe("")
	delay := 160 * time.Second
	switch {
	case room.Dispatches >= ordinaryDispatchLimit-1 && room.UnverifiedAt == nil:
		delay = time.Minute
	case room.UnverifiedAt != nil:
		delay = s.jitter(10 * time.Minute)
	case ack && room.Dispatches == 0:
		delay = 10 * time.Second
	case ack:
		delay = time.Minute
	}
	return CancelProgress{
		Delay: delay, State: "dispatching", BrokerOK: true,
		UnlinkedACK: ack, Connection: target.LastConnection,
	}
}

func (s *CancellationRecovery) maintain(ctx context.Context) {
	var cursor CancelRoomCursor
	var nextPrune time.Time
	runCancellationLoop(ctx, 5*time.Second, func(ctx context.Context) {
		step, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		err := s.store.MaterializeCancellation(step)
		if err == nil {
			cursor, err = s.store.SweepCancellation(step, cursor)
		}
		if err == nil {
			var closed int64
			closed, err = s.store.ExpireCancellation(step)
			s.add("closed_tracking_total", closed)
		}
		if err != nil {
			slog.WarnContext(step, "maintain VoIP cancellation schedule", "err", err)
			return
		}
		s.maintained.Store(s.now().UnixMilli())
		if s.now().Before(nextPrune) {
			return
		}
		removed, err := s.store.PruneCancellation(step)
		if err != nil {
			slog.WarnContext(step, "prune VoIP cancellation history", "err", err)
		} else if removed == 0 {
			nextPrune = s.now().Add(24 * time.Hour)
		}
	})
}

func (s *CancellationRecovery) sampleRisk(ctx context.Context) {
	bounded, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	values, err := s.store.CancellationRisk(bounded)
	if err != nil {
		slog.WarnContext(bounded, "sample VoIP cancellation risk", "err", err)
		return
	}
	values[CancelMetricsPrefix+"_risk_measured_at_ms"] = s.now().UnixMilli()
	s.risk.Store(&values)
}

func (s *CancellationRecovery) observe(fault string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fault == "" {
		s.failures = [3]time.Time{}
	} else {
		s.failures[0], s.failures[1], s.failures[2] = s.failures[1], s.failures[2], s.now()
	}
	s.lastFault = fault
}

func (s *CancellationRecovery) recoverFault(fault string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastFault == fault {
		s.failures = [3]time.Time{}
		s.lastFault = ""
	}
}

func (s *CancellationRecovery) add(name string, n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.totals[CancelMetricsPrefix+"_"+name] += n
}

func (s *CancellationRecovery) countOutcome(result CancelProgress) {
	switch {
	case result.UnlinkedACK:
		s.add("dispatch_unlinked_ack_total", 1)
	case result.BrokerOK:
		s.add("dispatch_broker_only_total", 1)
	case result.State == "publish_failed":
		s.add("dispatch_failed_total", 1)
	case result.State == "waiting_online" || result.State == "presence_unknown" || result.State == "guarded":
		s.add("deferred_"+result.State+"_total", 1)
	}
}

func (s *CancellationRecovery) Health(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.maintained.Load()
	switch {
	case at == 0 || s.now().UnixMilli()-at > time.Minute.Milliseconds():
		return errors.New("VoIP cancellation maintenance is stale")
	case s.failures[0].After(s.now().Add(-5 * time.Minute)):
		return errors.New("VoIP cancellation attempts are failing")
	default:
		return nil
	}
}

func (s *CancellationRecovery) Metrics() map[string]int64 {
	values := map[string]int64{
		CancelMetricsPrefix + "_v2":               1,
		CancelMetricsPrefix + "_maintained_at_ms": s.maintained.Load(),
	}
	if risk := s.risk.Load(); risk != nil {
		for key, v := range *risk {
			values[key] = v
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, v := range s.totals {
		values[key] = v
	}
	if s.failures[0].After(s.now().Add(-5 * time.Minute)) {
		values[CancelMetricsPrefix+"_failure_"+s.lastFault] = 1
	}
	return values
}

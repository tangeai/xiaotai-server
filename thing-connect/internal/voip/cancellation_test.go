package voip

import (
	"context"
	"errors"
	"testing"
	"time"

	"thing-connect/internal/config"
)

type testCancelPublisher struct {
	calls   int
	command bool
	ack     bool
	err     error
}

func (p *testCancelPublisher) PublishCancellation(_ context.Context, _ SharedRoom, command bool) (bool, error) {
	p.calls++
	p.command = command
	return p.ack, p.err
}

func TestVoipCancellationDeliveryEvidence(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	reconnected := now.Add(time.Second)
	old := now.Add(-time.Second)
	pending := now.Add(-time.Minute)
	v2 := config.VoipCommandDevice{BoardModel: "test-board", FirmwareVersion: "test-build"}
	room := CancelRoom{Lease: now.Add(30 * time.Second), PendingSince: pending}
	target := CancelTarget{BoardModel: v2.BoardModel, FirmwareVersion: v2.FirmwareVersion, LastConnection: &now}
	online := CancelPresence{Online: true}
	for _, tc := range []struct {
		name       string
		setup      func(*CancelRoom, *CancelTarget, *CancelPresence)
		ack        bool
		failure    bool
		state      string
		delay      time.Duration
		publish    bool
		command    bool
		unverified bool
		connection *time.Time
	}{
		{name: "Redis unknown", setup: func(_ *CancelRoom, _ *CancelTarget, p *CancelPresence) { p.Unknown = true }, state: "presence_unknown", delay: 30 * time.Second},
		{name: "offline recently", setup: func(_ *CancelRoom, _ *CancelTarget, p *CancelPresence) { p.Online = false }, state: "waiting_online", delay: time.Minute},
		{name: "offline for hours", setup: func(r *CancelRoom, _ *CancelTarget, p *CancelPresence) {
			p.Online = false
			r.PendingSince = now.Add(-time.Hour)
		}, state: "waiting_online", delay: 5 * time.Minute},
		{name: "outbound protected", setup: func(_ *CancelRoom, _ *CancelTarget, p *CancelPresence) { p.Guarded = true }, state: "guarded", delay: 10 * time.Second},
		{name: "Broker rejects", failure: true, state: "publish_failed", delay: 30 * time.Second, publish: true, command: true},
		{name: "unlisted version uses notify", setup: func(_ *CancelRoom, x *CancelTarget, _ *CancelPresence) { x.FirmwareVersion = "other" }, state: "dispatching", delay: 160 * time.Second, publish: true, connection: &now},
		{name: "ACK first attempt", ack: true, state: "dispatching", delay: 10 * time.Second, publish: true, command: true, connection: &now},
		{name: "third delivery grace", setup: func(r *CancelRoom, _ *CancelTarget, _ *CancelPresence) { r.Dispatches = 2 }, state: "dispatching", delay: time.Minute, publish: true, command: true, connection: &now},
		{name: "no fourth ordinary attempt", setup: func(r *CancelRoom, _ *CancelTarget, _ *CancelPresence) { r.Dispatches = 3 }, state: "unverified", delay: 10 * time.Minute, unverified: true},
		{name: "late epoch establishes baseline only", setup: func(r *CancelRoom, _ *CancelTarget, _ *CancelPresence) { r.Dispatches = 3; r.UnverifiedAt = &now }, state: "unverified", delay: 10 * time.Minute, connection: &now},
		{name: "older epoch cannot trigger send", setup: func(r *CancelRoom, x *CancelTarget, _ *CancelPresence) {
			r.Dispatches = 3
			r.UnverifiedAt = &now
			r.LastConnection = &now
			x.LastConnection = &old
		}, state: "unverified", delay: 10 * time.Minute, connection: &old},
		{name: "trusted reconnect", setup: func(r *CancelRoom, x *CancelTarget, _ *CancelPresence) {
			r.Dispatches = 3
			r.UnverifiedAt = &now
			r.LastConnection = &old
			x.LastConnection = &reconnected
		}, state: "dispatching", delay: 10 * time.Minute, publish: true, command: true, connection: &reconnected},
		{name: "same reconnect does not resend", setup: func(r *CancelRoom, x *CancelTarget, _ *CancelPresence) {
			r.Dispatches = 3
			r.UnverifiedAt = &now
			r.LastConnection = &reconnected
			x.LastConnection = &reconnected
		}, state: "unverified", delay: 10 * time.Minute, connection: &reconnected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &testCancelPublisher{ack: tc.ack}
			if tc.failure {
				p.err = errors.New("broker unavailable")
			}
			s := &CancellationRecovery{
				publisher: p, command: map[config.VoipCommandDevice]bool{v2: true},
				now: func() time.Time { return now }, jitter: func(d time.Duration) time.Duration { return d },
			}
			r, x, check := room, target, online
			if tc.setup != nil {
				tc.setup(&r, &x, &check)
			}
			got := s.planDispatch(context.Background(), r, x, check)
			if got.State != tc.state || got.Delay != tc.delay || got.BrokerOK != (tc.publish && !tc.failure) ||
				got.UnlinkedACK != tc.ack || got.Unverified != tc.unverified || got.Connection != tc.connection ||
				(p.calls == 1) != tc.publish || p.command != tc.command {
				t.Fatalf("progress=%+v publisher=%+v", got, p)
			}
		})
	}
}

func TestVoipCancellationHealthRecovers(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := &CancellationRecovery{now: func() time.Time { return now }}
	ctx := context.Background()
	if s.Health(ctx) == nil {
		t.Fatal("absent maintenance sample was healthy")
	}
	s.maintained.Store(now.UnixMilli())
	s.observe("mqtt")
	s.observe("mqtt")
	if err := s.Health(ctx); err != nil {
		t.Fatal(err)
	}
	s.observe("presence")
	if s.Health(ctx) == nil {
		t.Fatal("three recent failures were healthy")
	}
	s.observe("")
	if err := s.Health(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(61 * time.Second)
	if s.Health(ctx) == nil {
		t.Fatal("stale maintenance sample was healthy")
	}
}

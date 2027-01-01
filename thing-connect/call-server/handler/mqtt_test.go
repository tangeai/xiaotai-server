package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/call-server/apiresp"
	"thing-connect/internal/call"
	"thing-connect/internal/config"
)

type unbindRooms struct{ call.Rooms }

func (unbindRooms) EndCurrent(context.Context, string, int64) (*call.Room, error) {
	return nil, nil //nolint:nilnil // The store returns no room when there is no active call.
}

type committingContacts struct{ commit func() }

func (committingContacts) UnboundRevision(context.Context, string) (int64, error) {
	return 1, nil
}

func (c committingContacts) DeleteUnboundContacts(context.Context, string, int64) ([]string, error) {
	c.commit()
	return []string{"peer1", "peer2"}, nil
}

type unbindPublishFunc func(context.Context, string, byte, any) error

func (f unbindPublishFunc) PublishContext(ctx context.Context, topic string, qos byte, msg any) error {
	return f(ctx, topic, qos, msg)
}

func (unbindPublishFunc) IsOnline(context.Context, string) bool { return true }

type unbindPublisher struct{}

func (unbindPublisher) PublishCallNotification(context.Context, call.Notification) error { return nil }

func TestInternalUnbindPublishesAfterRequestCancellation(t *testing.T) {
	type traceKey struct{}
	parent := context.WithValue(context.Background(), traceKey{}, "unbind-trace")
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	cfg := &config.Config{}
	cfg.Internal.Key = "test-internal-key"
	var topics []string
	var batchContext context.Context
	server := &Server{
		cfg:             cfg,
		rooms:           call.NewService(callPresenceOK, unbindRooms{}, unbindPublisher{}),
		cleanupContacts: committingContacts{commit: cancel},
		broker: unbindPublishFunc(func(publishCtx context.Context, topic string, qos byte, msg any) error {
			if ctx.Err() != context.Canceled || publishCtx.Err() != nil || publishCtx.Value(traceKey{}) != "unbind-trace" {
				t.Fatalf("request error=%v, publish error=%v, trace=%v", ctx.Err(), publishCtx.Err(), publishCtx.Value(traceKey{}))
			}
			deadline, ok := publishCtx.Deadline()
			if remaining := time.Until(deadline); !ok || remaining <= 0 || remaining > 5*time.Second {
				t.Fatalf("publish deadline remaining=%v, present=%v", remaining, ok)
			}
			if batchContext == nil {
				batchContext = publishCtx
			} else if batchContext != publishCtx {
				t.Fatal("unbind peers did not share the notification budget")
			}
			env, ok := msg.(envelope)
			wantPayload := map[string]any{"action": "delete", "contact_type": "device", "peer_id": "unbound"}
			if !ok || qos != 1 || env.Type != "callers_update" || env.Channel != "device" || !reflect.DeepEqual(env.Msg, wantPayload) {
				t.Fatalf("unexpected notification: qos=%d, msg=%+v", qos, msg)
			}
			topics = append(topics, topic)
			return nil
		}),
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/call/internal/unbind", strings.NewReader(`{"device_id":"unbound"}`)).WithContext(ctx)
	c.Request.Header.Set("X-Internal-Key", cfg.Internal.Key)
	server.postInternalUnbind(c)

	var body struct{ Code int }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK || body.Code != apiresp.CodeOK {
		t.Fatalf("unexpected response: status=%d body=%s err=%v", rec.Code, rec.Body.String(), err)
	}
	if want := []string{"device/sn_peer1/notify", "device/sn_peer2/notify"}; !reflect.DeepEqual(topics, want) {
		t.Fatalf("publish topics=%v, want %v", topics, want)
	}
	if batchContext.Err() != context.Canceled {
		t.Fatal("notification budget was not released")
	}
}

func callPresenceOK(context.Context) (bool, error) { return true, nil }

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"thing-connect/internal/voip"
	"thing-connect/voip-server/apiresp"
)

type ownerGrantStore struct{ voip.AuthorizationStore }

func (ownerGrantStore) GrantForUser(context.Context, string, int64) (voip.DeviceGrant, error) {
	return voip.DeviceGrant{}, nil
}

type voipPublishFunc func(context.Context, string, byte, any) error

func (f voipPublishFunc) PublishContext(ctx context.Context, topic string, qos byte, msg any) error {
	return f(ctx, topic, qos, msg)
}

func TestUserCancelPublishesWithRequestContext(t *testing.T) {
	tests := []struct {
		name string
		ctx  func() (context.Context, context.CancelFunc)
		want error
	}{
		{"cancel during publish", func() (context.Context, context.CancelFunc) {
			return context.WithCancel(context.Background())
		}, context.Canceled},
		{"request deadline exceeded", func() (context.Context, context.CancelFunc) {
			return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		}, context.DeadlineExceeded},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := tt.ctx()
			defer cancel()
			published := false
			s := &Server{
				authorizations: ownerGrantStore{},
				broker: voipPublishFunc(func(got context.Context, topic string, qos byte, _ any) error {
					published = true
					cancel()
					if got != ctx || !errors.Is(got.Err(), tt.want) || topic != "device/sn_dev/notify" || qos != 1 {
						t.Fatalf("unexpected publish context or topic: err=%v topic=%q qos=%d", got.Err(), topic, qos)
					}
					return got.Err()
				}),
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Set("user_id", int64(1))
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/voip/user/cancel", strings.NewReader(`{"device_id":"dev","wx_room_id":"room"}`)).WithContext(ctx)
			s.postUserCancel(c)

			var body struct{ Code int }
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK || body.Code != apiresp.ErrInternal || !published {
				t.Fatalf("unexpected response: status=%d body=%s published=%v err=%v", rec.Code, rec.Body.String(), published, err)
			}
		})
	}
}

func TestPublishAuthUpdateSeparatesCommittedNotificationFromRequest(t *testing.T) {
	type traceKey struct{}
	parent := context.WithValue(context.Background(), traceKey{}, "auth-trace")
	ctx, cancel := context.WithDeadline(parent, time.Now().Add(-time.Second))
	defer cancel()
	var notificationCtx context.Context
	s := &Server{broker: voipPublishFunc(func(got context.Context, topic string, qos byte, _ any) error {
		notificationCtx = got
		if got.Err() != nil || got.Value(traceKey{}) != "auth-trace" || topic != "device/sn_dev/notify" || qos != 1 {
			t.Fatalf("unexpected notification: err=%v trace=%v topic=%q qos=%d", got.Err(), got.Value(traceKey{}), topic, qos)
		}
		deadline, ok := got.Deadline()
		if remaining := time.Until(deadline); !ok || remaining <= 0 || remaining > 5*time.Second {
			t.Fatalf("notification deadline remaining=%v, present=%v", remaining, ok)
		}
		return nil
	})}

	s.publishAuthUpdate(ctx, "dev")
	if notificationCtx == nil || notificationCtx.Err() != context.Canceled {
		t.Fatal("notification was not published and its context released")
	}
}

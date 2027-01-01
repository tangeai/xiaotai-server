package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"thing-connect/internal/testenv"
	"thing-connect/voip-server/wechat"
)

type completionFault struct {
	key       string
	remaining int
	after     bool
}

func (f *completionFault) DialHook(next redis.DialHook) redis.DialHook { return next }
func (f *completionFault) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (f *completionFault) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, c redis.Cmder) error {
		a := c.Args()
		if c.Name() == "eval" && len(a) > 5 && a[3] == f.key && a[5] == "done" && f.remaining > 0 {
			f.remaining--
			if f.after {
				if err := next(ctx, c); err != nil {
					return err
				}
			}
			return context.DeadlineExceeded
		}
		return next(ctx, c)
	}
}

func TestVoipNotificationOwnership(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	a := &Server{rdb: testenv.OpenRedisOrSkip(t, cfg)}
	b := &Server{rdb: testenv.OpenRedisOrSkip(t, cfg)}
	defer a.rdb.Close()
	defer b.rdb.Close()
	ctx := context.Background()
	const app, room = "ownership-test", "dedupe"
	key := voipNotificationKey(app, room)
	defer a.rdb.Del(ctx, key)
	acquire := func(s *Server, owner string) {
		t.Helper()
		if ok, err := s.AcquireVoipNotification(ctx, app, room, owner); err != nil || !ok {
			t.Fatal(owner, err)
		}
	}
	acquire(a, "old")
	if ttl := a.rdb.TTL(ctx, key).Val(); ttl < 9*time.Minute {
		t.Fatal(ttl)
	}
	if err := a.rdb.PExpire(ctx, key, time.Millisecond).Err(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	acquire(b, "new")
	a.ReleaseVoipNotification(ctx, app, room, "old", false)
	if a.BeginVoipPublish(ctx, app, room, "old") == nil {
		t.Fatal("expired owner published")
	}
	if err := b.rdb.PExpire(ctx, key, 5*time.Second).Err(); err != nil {
		t.Fatal(err)
	}
	if err := b.BeginVoipPublish(ctx, app, room, "new"); err != nil {
		t.Fatal(err)
	}
	if ttl := a.rdb.TTL(ctx, key).Val(); ttl < 9*time.Minute {
		t.Fatal("window not renewed", ttl)
	}
	a.ReleaseVoipNotification(ctx, app, room, "old", true)
	if a.CompleteVoipNotification(ctx, app, room, "old") == nil {
		t.Fatal("stale completion")
	}
	if err := b.CompleteVoipNotification(ctx, app, room, "new"); err != nil {
		t.Fatal(err)
	}
	b.ReleaseVoipNotification(ctx, app, room, "new", true)
	if got := a.rdb.Get(ctx, key).Val(); got != "done" {
		t.Fatal(got)
	}
	a.rdb.Del(ctx, key)
	acquire(a, "failed")
	a.ReleaseVoipNotification(ctx, app, room, "failed", false)
	if a.rdb.Exists(ctx, key).Val() != 0 {
		t.Fatal("pre-publish release failed")
	}
}

// Two independent clients with shared Redis and no shared in-process reservation.
type callbackProfile struct {
	wechat.NotificationDeduper
	usage *atomic.Int32
}

func (callbackProfile) GetDeviceProfile(context.Context, string) (string, error) {
	return `{"audio_rate":8000,"audio_channels":1}`, nil
}
func (callbackProfile) GetDeviceVoipContactRemark(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (p callbackProfile) RecordIncomingCall(string) { p.usage.Add(1) }

type callbackBroker struct {
	count  atomic.Int32
	reject atomic.Bool
}

func (b *callbackBroker) PublishContext(context.Context, string, byte, any) error {
	if b.reject.Swap(false) {
		return mqtt.ErrNotConnected
	}
	b.count.Add(1)
	return nil
}

func TestVoipNotificationConcurrentReplay(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	a := &Server{rdb: testenv.OpenRedisOrSkip(t, cfg)}
	b := &Server{rdb: testenv.OpenRedisOrSkip(t, cfg)}
	defer a.rdb.Close()
	defer b.rdb.Close()
	ctx := context.Background()
	const app = "concurrent-test"
	key := voipNotificationKey(app, "concurrent-room")
	defer a.rdb.Del(ctx, key)
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"code":0,"data":{"peer_id":"fixture","token":"fixture"}}`))
	}))
	defer tokens.Close()
	var usage atomic.Int32
	broker := new(callbackBroker)
	post := func(s *Server) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/notification?signature=d4165bffb097ee301b4364296e6a865bd9562417&timestamp=1614900000&nonce=123456", strings.NewReader(`<xml><MsgType>event</MsgType><Event>iot_voip_notify</Event><Action>join_voip_room</Action><Sn>fixture-device</Sn><RoomId>concurrent-room</RoomId><Payload>{"room_type":"voice"}</Payload></xml>`))
		wechat.HandleNotification(c, app, wechat.WxAppCfg{ModelID: "model", Token: "testtoken"}, wechat.TirtcServerCfg{BaseURL: tokens.URL, AccessID: "id", AppID: "app", SecretKey: "secret"}, broker, callbackProfile{s, &usage}, nil)
		var result struct {
			Code int `json:"errcode"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Error(err)
		}
		return result.Code
	}
	broker.reject.Store(true)
	if post(a) != wechat.ErrCodeWxaPushToDeviceFailed || a.rdb.Exists(ctx, key).Val() != 0 || usage.Load() != 0 {
		t.Fatal("definite rejection not retryable")
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(s *Server) {
			defer wg.Done()
			if code := post(s); code != 0 && code != wechat.ErrCodeWxaPushToDeviceFailed {
				t.Error(code)
			}
		}([]*Server{a, b}[i%2])
	}
	wg.Wait()
	state := a.rdb.Get(ctx, key).Val()
	if state != "done" || post(b) != 0 || usage.Load() != 1 || broker.count.Load() != 1 {
		t.Fatal(state, usage.Load(), broker.count.Load())
	}
	t.Logf("20 concurrent callbacks and replay state=%s publishes=%d usage=%d", state, broker.count.Load(), usage.Load())
}

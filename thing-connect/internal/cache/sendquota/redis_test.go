package sendquota_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"thing-connect/internal/cache/sendquota"
	"thing-connect/internal/sendlimit"
	"thing-connect/internal/testenv"
)

func TestRedisFixedWindowAdmission(t *testing.T) {
	r := testenv.OpenRedisOrSkip(t, testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml"))
	defer r.Close()
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		parse func(json.RawMessage) (sendlimit.Policy, error)
		raw   string
	}{
		{"email", sendlimit.Email, sendlimit.EmailDefault},
		{"sms", sendlimit.SMS, sendlimit.SMSDefault},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := c.parse([]byte(c.raw))
			if err != nil {
				t.Fatal(err)
			}
			prefix := fmt.Sprintf("fixture:%s:%d:", c.name, time.Now().UnixNano())
			defer func() {
				keys, _ := r.Keys(ctx, prefix+"*").Result()
				if len(keys) > 0 {
					r.Del(ctx, keys...)
				}
			}()
			admit := func(target, ip string) (time.Duration, error) {
				return sendquota.Reserve(ctx, r, prefix, "target:"+target, "ip:"+ip, prefix+"cooldown:"+target, p)
			}
			check := func(target, ip string, want time.Duration) {
				t.Helper()
				d, err := admit(target, ip)
				if err != nil || d > want || d < want-time.Second || want > 0 && d == 0 {
					t.Fatalf("got %v want %v err %v", d, want, err)
				}
			}
			check("a", "1", 0)
			check("a", "2", time.Minute)
			p.IP = 1
			check("b", "1", 15*time.Minute)
			check("b", "2", 0)
			p.Target = 1
			check("a", "3", 15*time.Minute)
			p.TargetDay = 1
			check("a", "3", 24*time.Hour)
			p.IPDay = 1
			check("c", "1", 24*time.Hour)
			p.Minute = 2
			check("c", "3", time.Minute)
			p.Day = 2
			check("c", "3", 24*time.Hour)
			if err := r.PExpire(ctx, prefix+"global:day", 2500*time.Millisecond).Err(); err != nil {
				t.Fatal(err)
			}
			p.Minute = 50
			check("c", "3", 2500*time.Millisecond)
			if err := r.Persist(ctx, prefix+"global:day").Err(); err != nil {
				t.Fatal(err)
			}
			check("c", "3", 24*time.Hour)
			p.Day = 9
			var wg sync.WaitGroup
			var accepted atomic.Int32
			for i := 0; i < 40; i++ {
				k := fmt.Sprint(i + 10)
				wg.Add(1)
				go func() {
					defer wg.Done()
					d, err := admit(k, k)
					if err != nil {
						t.Error(err)
					} else if d == 0 {
						accepted.Add(1)
					}
				}()
			}
			wg.Wait()
			if accepted.Load() != 7 || r.Get(ctx, prefix+"global:minute").Val() != "9" || r.Get(ctx, prefix+"global:day").Val() != "9" {
				t.Fatal("inconsistent concurrent admissions")
			}
		})
	}
}

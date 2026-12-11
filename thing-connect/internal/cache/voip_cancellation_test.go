package cache_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"thing-connect/internal/cache"
	"thing-connect/internal/testenv"
	"thing-connect/internal/voip"
)

func TestVoipCancellationPresenceDistinguishesMissingAndFailure(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	defer client.Close()
	ctx := context.Background()
	prefix := fmt.Sprintf("voip-schedule-%d-", time.Now().UnixNano())
	online, missing, wrongType := prefix+"online", prefix+"missing", prefix+"wrong-type"
	onlineKey, guardKey := "online:sn_"+online, cache.VoipDeviceCallGuardKey(online)
	badKey := "online:sn_" + wrongType
	defer client.Del(ctx, onlineKey, guardKey, badKey)
	if err := client.Set(ctx, onlineKey, "1", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.Set(ctx, guardKey, "new-call", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.LPush(ctx, badKey, "not-a-string").Err(); err != nil {
		t.Fatal(err)
	}
	presence := cache.NewVoipCancellationPresence(client)
	got := presence.CancellationPresence(ctx, []string{missing, wrongType, online})
	if got[missing] != (voip.CancelPresence{}) || got[wrongType] != (voip.CancelPresence{Unknown: true}) ||
		got[online] != (voip.CancelPresence{Online: true, Guarded: true}) {
		t.Fatalf("one failing GET changed the batch's device states: %+v", got)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if actual := presence.CancellationPresence(canceled, []string{online}); !actual[online].Unknown {
		t.Fatalf("failed snapshot marked known: %+v", actual)
	}
}

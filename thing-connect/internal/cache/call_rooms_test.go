package cache_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"thing-connect/internal/cache"
	"thing-connect/internal/call"
	"thing-connect/internal/testenv"
)

type roomFixture struct {
	store  *cache.CallRooms
	rdb    *redis.Client
	prefix string
}

func newRoomFixture(t *testing.T) *roomFixture {
	t.Helper()
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	f := &roomFixture{cache.NewCallRooms(rdb), rdb, "test-call-" + uuid.NewString() + ":"}
	t.Cleanup(func() {
		ctx := context.Background()
		active, err := rdb.ZRange(ctx, "call:rooms:active", 0, -1).Result()
		if err != nil {
			t.Error(err)
		}
		for _, id := range active {
			if strings.HasPrefix(id, f.prefix) {
				rdb.ZRem(ctx, "call:rooms:active", id)
			}
		}
		ids, err := rdb.ZRange(ctx, "call:outbox:age", 0, -1).Result()
		if err != nil {
			t.Error(err)
		}
		for _, id := range ids {
			if strings.HasPrefix(id, f.prefix) {
				n := rdb.LLen(ctx, "call:outbox:room:"+id).Val()
				rdb.Del(ctx, "call:outbox:room:"+id)
				rdb.ZRem(ctx, "call:outbox:due", id)
				rdb.ZRem(ctx, "call:outbox:age", id)
				rdb.HDel(ctx, "call:outbox:leases", id)
				rdb.HDel(ctx, "call:outbox:attempts", id)
				rdb.DecrBy(ctx, "call:outbox:count", n)
			}
		}
		for _, pattern := range []string{"room:" + f.prefix + "*", "room:lock:" + f.prefix + "*", "room:unbound-revision:" + f.prefix + "*"} {
			var cursor uint64
			for {
				keys, next, err := rdb.Scan(ctx, cursor, pattern, 100).Result()
				if err != nil {
					t.Error(err)
					break
				}
				if len(keys) > 0 {
					if err := rdb.Del(ctx, keys...).Err(); err != nil {
						t.Error(err)
					}
				}
				cursor = next
				if cursor == 0 {
					break
				}
			}
		}
		_ = rdb.Close()
	})
	return f
}
func (f *roomFixture) create(t *testing.T, id, caller string, targets ...string) call.Room {
	t.Helper()
	r := call.Room{RoomID: f.prefix + id, Caller: f.prefix + caller, CallType: "audio", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	for _, target := range targets {
		r.Targets = append(r.Targets, f.prefix+target)
	}
	existing, err := f.store.Create(context.Background(), r, nil, call.DefaultRoomPolicy())
	if err != nil || existing != "" {
		t.Fatalf("create: existing=%s err=%v", existing, err)
	}
	return r
}
func (f *roomFixture) lock(t *testing.T, device string) string {
	t.Helper()
	value, err := f.rdb.Get(context.Background(), "room:lock:"+device).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		t.Fatal(err)
	}
	return value
}
func TestCallRoomsStaleEndPreservesNewOwnership(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	old := f.create(t, "old", "a", "b")
	if _, err := f.store.Answer(ctx, old.RoomID, old.Caller, old.Targets[0], false, call.DefaultRoomPolicy()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.End(ctx, old.RoomID, old.Caller, false, "hangup"); err != nil {
		t.Fatal(err)
	}
	newer := f.create(t, "new", "a", "b")
	if _, err := f.store.Answer(ctx, newer.RoomID, newer.Caller, newer.Targets[0], false, call.DefaultRoomPolicy()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.End(ctx, old.RoomID, old.Caller, false, "hangup"); !errors.Is(err, call.ErrNotFound) {
		t.Fatal(err)
	}
	for _, id := range []string{newer.Caller, newer.Targets[0]} {
		if got := f.lock(t, id); got != newer.RoomID {
			t.Fatalf("late cleanup changed owner: %q", got)
		}
	}
	// Also cover a legacy room left behind while its device lock has moved on.
	legacy := f.create(t, "legacy", "other", "b")
	if err := f.rdb.HSet(ctx, "room:"+legacy.RoomID, "answered_by", newer.Targets[0], "status", "answered").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.End(ctx, legacy.RoomID, legacy.Caller, false, "hangup"); err != nil {
		t.Fatal(err)
	}
	if got := f.lock(t, newer.Targets[0]); got != newer.RoomID {
		t.Fatal("legacy cleanup removed a newer callee lock")
	}
}
func TestCallRoomsAnswerCancelRace(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	for i := 0; i < 40; i++ {
		r := f.create(t, uuid.NewString(), "caller", "callee")
		start := make(chan struct{})
		errs := make(chan error, 2)
		go func() {
			<-start
			_, err := f.store.Answer(ctx, r.RoomID, r.Caller, r.Targets[0], false, call.DefaultRoomPolicy())
			errs <- err
		}()
		go func() { <-start; _, err := f.store.End(ctx, r.RoomID, r.Caller, true, "hangup"); errs <- err }()
		close(start)
		for n := 0; n < 2; n++ {
			if err := <-errs; err != nil && !errors.Is(err, call.ErrNotFound) {
				t.Fatal(err)
			}
		}
		if got, err := f.store.Get(ctx, r.RoomID); err != nil || got != nil {
			t.Fatalf("cancelled room recreated: %+v %v", got, err)
		}
		for _, id := range []string{r.Caller, r.Targets[0]} {
			if got := f.lock(t, id); got != "" {
				t.Fatalf("orphan lock after cancel: %s", got)
			}
		}
		if exists := f.rdb.Exists(ctx, "room:"+r.RoomID+":answered").Val(); exists != 0 {
			t.Fatal("orphan answer key")
		}
	}
}
func TestCallRoomsConcurrentWinnersAndIdempotentRetry(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	r := f.create(t, "race", "caller", "b", "c")
	var wg sync.WaitGroup
	results := make(chan call.AnswerResult, 2)
	errs := make(chan error, 2)
	for _, target := range r.Targets {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			res, err := f.store.Answer(ctx, r.RoomID, r.Caller, id, false, call.DefaultRoomPolicy())
			results <- res
			errs <- err
		}(target)
	}
	wg.Wait()
	close(results)
	close(errs)
	successes := 0
	winner := ""
	for err := range errs {
		if err == nil {
			successes++
		} else if !errors.Is(err, call.ErrAnswered) {
			t.Fatal(err)
		}
	}
	for result := range results {
		if result.First {
			winner = result.Room.AnsweredBy
		}
	}
	if successes != 1 || winner == "" {
		t.Fatalf("successes=%d winner=%q", successes, winner)
	}
	before := f.rdb.PTTL(ctx, "room:"+r.RoomID).Val()
	again, err := f.store.Answer(ctx, r.RoomID, r.Caller, winner, false, call.DefaultRoomPolicy())
	if err != nil || again.First || again.Previous != nil {
		t.Fatalf("not idempotent: %+v %v", again, err)
	}
	if after := f.rdb.PTTL(ctx, "room:"+r.RoomID).Val(); after > before {
		t.Fatal("retry extended room lifetime")
	}
	for _, id := range r.Targets {
		res, err := f.store.Reject(ctx, r.RoomID, id, "decline")
		if err != nil || res.Applied || res.AllRejected {
			t.Fatalf("late rejection changed active room: %+v %v", res, err)
		}
	}
	if got := f.lock(t, winner); got != r.RoomID {
		t.Fatal("late rejection released winner")
	}
}
func TestCallRoomsConcurrentSwitchKeepsSingleOwner(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	a := f.create(t, "a", "caller-a", "callee")
	b := f.create(t, "b", "caller-b", "callee")
	errs := make(chan error, 2)
	for _, r := range []call.Room{a, b} {
		go func(r call.Room) {
			_, err := f.store.Answer(ctx, r.RoomID, r.Caller, r.Targets[0], false, call.DefaultRoomPolicy())
			errs <- err
		}(r)
	}
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	current, err := f.store.Current(ctx, a.Targets[0])
	if err != nil || current == nil {
		t.Fatalf("current: %+v %v", current, err)
	}
	for _, r := range []call.Room{a, b} {
		got, err := f.store.Get(ctx, r.RoomID)
		if err != nil {
			t.Fatal(err)
		}
		if r.RoomID == current.RoomID {
			if got == nil || f.lock(t, r.Caller) != r.RoomID {
				t.Fatal("winner lost caller lock")
			}
		} else if got != nil || f.lock(t, r.Caller) != "" {
			t.Fatal("old room survived auto-switch")
		}
	}
}
func TestCallRoomsLegacyDuplicateTargetsAndOrphanLock(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	r := f.create(t, "duplicates", "caller", "callee", "callee")
	result, err := f.store.Reject(ctx, r.RoomID, r.Targets[0], "decline")
	if err != nil || !result.AllRejected {
		t.Fatalf("distinct targets not accounted for: %+v %v", result, err)
	}
	if got := f.lock(t, r.Caller); got != "" {
		t.Fatal("caller remains locked")
	}
	if err := f.rdb.Set(ctx, "room:lock:"+r.Caller, r.RoomID, time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	got, err := f.store.Current(ctx, r.Caller)
	if err != nil || got != nil || f.lock(t, r.Caller) != "" {
		t.Fatalf("orphan lock not recovered: %+v %v", got, err)
	}
}

func roomCancels(t *testing.T, f *roomFixture, id string) map[string]string {
	t.Helper()
	rows, err := f.rdb.LRange(context.Background(), "call:outbox:room:"+id, 0, -1).Result()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, row := range rows {
		var e call.Notification
		if err := json.Unmarshal([]byte(row), &e); err != nil {
			t.Fatal(err)
		}
		if e.Kind == "room_cancel" {
			got[e.Target] = e.Payload["reason"]
		}
	}
	return got
}

func TestCallRoomsEndCurrentMatchesUnboundEnd(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	if r, err := f.store.EndCurrent(ctx, f.prefix+"idle", 1); err != nil || r != nil {
		t.Fatalf("idle device: %+v %v", r, err)
	}

	ringing := f.create(t, "ringing", "caller", "a", "b")
	ended, err := f.store.EndCurrent(ctx, ringing.Caller, 1)
	if err != nil || ended == nil || ended.RoomID != ringing.RoomID {
		t.Fatalf("caller unbind: %+v %v", ended, err)
	}
	want := map[string]string{ringing.Targets[0]: "unbound", ringing.Targets[1]: "unbound"}
	if got := roomCancels(t, f, ringing.RoomID); !reflect.DeepEqual(got, want) {
		t.Fatalf("caller unbind cancels=%v", got)
	}

	answered := f.create(t, "answered", "caller-2", "c", "d")
	if _, err := f.store.Answer(ctx, answered.RoomID, answered.Caller, answered.Targets[0], false, call.DefaultRoomPolicy()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.EndCurrent(ctx, answered.Targets[0], 1); err != nil {
		t.Fatal(err)
	}
	if got := roomCancels(t, f, answered.RoomID); !reflect.DeepEqual(got, map[string]string{answered.Caller: "unbound", answered.Targets[1]: "accepted_by_other"}) {
		t.Fatalf("callee unbind cancels=%v", got)
	}
	for _, device := range []string{answered.Caller, answered.Targets[0]} {
		if r, err := f.store.Current(ctx, device); err != nil || r != nil {
			t.Fatalf("%s kept room: %+v %v", device, r, err)
		}
	}

	other := f.create(t, "other", "caller-3", "e")
	stray := f.prefix + "stray"
	if err := f.rdb.Set(ctx, "room:lock:"+stray, other.RoomID, time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	if r, err := f.store.EndCurrent(ctx, stray, 1); err != nil || r != nil {
		t.Fatalf("non-participant lock ended room: %+v %v", r, err)
	}
	if got, err := f.store.Get(ctx, other.RoomID); err != nil || got == nil {
		t.Fatalf("unrelated room released: %v", err)
	}
	if f.rdb.Exists(ctx, "room:lock:"+stray).Val() != 0 {
		t.Fatal("dangling lock retained")
	}
}

type proofProfile struct{ err error }

func (p *proofProfile) PublicSnapshot(context.Context, string) (map[string]map[string]json.RawMessage, error) {
	return nil, p.err
}
func TestRoomProofSurvivesProfileReplacement(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	p := &proofProfile{}
	proofs := call.NewConnectionProofs(f.store, p)
	r := call.Room{RoomID: f.prefix + "proof", Caller: f.prefix + "caller", Targets: []string{f.prefix + "peer"}, CallType: "audio", ProofRequired: true}
	if _, err := f.store.Create(ctx, r, nil, call.DefaultRoomPolicy()); err != nil {
		t.Fatal(err)
	}
	stored, err := f.store.Get(ctx, r.RoomID)
	if err != nil || stored == nil {
		t.Fatal(err)
	}
	if _, err = proofs.Required(ctx, *stored, false); !errors.Is(err, call.ErrProofUnsupported) {
		t.Fatal(err)
	}
	p.err = errors.New("profile unavailable")
	if required, err := proofs.Required(ctx, *stored, true); err != nil || !required {
		t.Fatal(required, err)
	}
	if _, err := proofs.Required(ctx, call.Room{Caller: r.Caller}, true); !errors.Is(err, p.err) {
		t.Fatal(err)
	}
}

func TestConcurrentProofUpgradeFencesStaleAnswers(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	r := f.create(t, "raceproof", "caller", "peer")
	key := "room:" + r.RoomID
	ttl := f.rdb.PTTL(ctx, key).Val()
	answer := func(required bool) (call.AnswerResult, error) {
		return f.store.Answer(ctx, r.RoomID, r.Caller, r.Targets[0], required, call.DefaultRoomPolicy())
	}
	var wg sync.WaitGroup
	for _, required := range []bool{true, false, true, false} {
		wg.Add(1)
		go func(strong bool) {
			defer wg.Done()
			res, err := answer(strong)
			if err != nil && (strong || !errors.Is(err, call.ErrForbidden)) {
				t.Error(err)
			}
			if strong && !res.Room.ProofRequired {
				t.Error("proof missing")
			}
		}(required)
	}
	wg.Wait()
	if _, err := answer(false); !errors.Is(err, call.ErrForbidden) {
		t.Fatal("accepted stale answer", err)
	}
	if res, err := answer(true); err != nil || res.First || !res.Room.ProofRequired {
		t.Fatal(res, err)
	}
	if left := f.rdb.PTTL(ctx, key).Val(); left <= ttl || left > call.DefaultRoomPolicy().AnsweredTTL {
		t.Fatal(left)
	}
}

func TestLegacyAnsweredRoomRetainsObservedGrant(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	r := f.create(t, "legacyproof", "caller", "peer")
	if _, err := f.store.Answer(ctx, r.RoomID, r.Caller, r.Targets[0], false, call.DefaultRoomPolicy()); err != nil {
		t.Fatal(err)
	}
	proofs := call.NewConnectionProofs(f.store, &proofProfile{})
	if _, err := proofs.Issue(ctx, r.RoomID, r.Caller, r.Targets[0]); err != nil {
		t.Fatal(err)
	}
	stored, err := f.store.Get(ctx, r.RoomID)
	if err != nil || stored == nil || !stored.ProofRequired {
		t.Fatal(stored, err)
	}
	if err := f.rdb.Del(ctx, "call:connection-proof:"+r.RoomID).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Answer(ctx, r.RoomID, r.Caller, r.Targets[0], false, call.DefaultRoomPolicy()); !errors.Is(err, call.ErrForbidden) {
		t.Fatal(err)
	}
}

// A weak request can be waiting for credentials while another request commits.
// Hold the old decision across both the upgrade and a later room replacement.
func TestCallRoomsDelayedWeakAnswerAcrossProofUpgradeAndHangup(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	r := f.create(t, "delayed", "caller", "peer")
	peer := r.Targets[0]
	answer := func(required bool) (call.AnswerResult, error) {
		return f.store.Answer(ctx, r.RoomID, r.Caller, peer, required, call.DefaultRoomPolicy())
	}
	if first, err := answer(false); err != nil || !first.First || first.Room.ProofRequired {
		t.Fatalf("legacy answer: %+v %v", first, err)
	}
	snapshot, err := f.store.Get(ctx, r.RoomID)
	if err != nil || snapshot == nil || snapshot.ProofRequired {
		t.Fatalf("before upgrade: %+v %v", snapshot, err)
	}
	keys := []string{"room:" + r.RoomID, "room:" + r.RoomID + ":answered", "room:lock:" + r.Caller, "room:lock:" + peer}
	deadlines := func() []int64 {
		t.Helper()
		var values []int64
		for _, key := range keys {
			at, err := f.rdb.Do(ctx, "PEXPIRETIME", key).Int64()
			if err != nil || at <= 0 {
				t.Fatalf("missing expiry for %s: %d %v", key, at, err)
			}
			values = append(values, at)
		}
		return values
	}
	before := deadlines()
	if res, err := answer(true); err != nil || res.First || !res.Room.ProofRequired {
		t.Fatalf("upgrade: %+v %v", res, err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(weak bool) {
			defer wg.Done()
			<-start
			if weak {
				if _, err := answer(snapshot.ProofRequired); !errors.Is(err, call.ErrForbidden) {
					t.Errorf("stale retry: %v", err)
				}
			} else if res, err := answer(true); err != nil || res.First || !res.Room.ProofRequired || res.Room.AnsweredBy != peer {
				t.Errorf("strong retry: %+v %v", res, err)
			}
		}(i%2 == 0)
	}
	close(start)
	wg.Wait()
	if after := deadlines(); !reflect.DeepEqual(before, after) {
		t.Fatalf("deadlines changed: %v -> %v", before, after)
	}
	if n, err := f.rdb.LLen(ctx, "call:outbox:room:"+r.RoomID).Result(); err != nil || n != 2 {
		t.Fatalf("want only incoming and answered notifications, got %d: %v", n, err)
	}
	ended, err := f.store.End(ctx, r.RoomID, peer, false, "hangup")
	if err != nil || ended == nil || !ended.ProofRequired || ended.AnsweredBy != peer {
		t.Fatalf("hangup: %+v %v", ended, err)
	}
	if n, err := f.rdb.Exists(ctx, keys...).Result(); err != nil || n != 0 {
		t.Fatalf("room or ownership survived hangup: %d %v", n, err)
	}
	next := f.create(t, "replacement", "caller", "peer")
	if res, err := f.store.Answer(ctx, next.RoomID, next.Caller, peer, false, call.DefaultRoomPolicy()); err != nil || !res.First || res.Room.ProofRequired {
		t.Fatalf("replacement: %+v %v", res, err)
	}
	for _, required := range []bool{snapshot.ProofRequired, true} {
		if _, err := answer(required); !errors.Is(err, call.ErrNotFound) {
			t.Fatalf("delayed answer after hangup: %v", err)
		}
	}
	for _, id := range []string{next.Caller, peer} {
		current, err := f.store.Current(ctx, id)
		if err != nil || current == nil || current.RoomID != next.RoomID || current.ProofRequired || current.AnsweredBy != peer {
			t.Fatalf("replacement ownership: %+v %v", current, err)
		}
	}
}

func callPresenceOK(context.Context) (bool, error) { return true, nil }

func TestCallRoomsOwnershipAndTTLUpgrade(t *testing.T) {
	ctx := context.Background()
	f := newRoomFixture(t)
	other := f.create(t, "other", "unrelated", "target")
	for _, owner := range []string{other.RoomID, f.prefix + "missing"} {
		a := owner + "-a"
		if err := f.rdb.Set(ctx, "room:lock:"+a, owner, time.Hour).Err(); err != nil {
			t.Fatal(err)
		}
		r := call.Room{RoomID: owner + "-new", Caller: a, Targets: []string{owner + "-b", owner + "-c"}, CallType: "audio"}
		p := call.RoomPolicy{RingTTL: time.Second, AnsweredTTL: time.Minute, ReapInterval: time.Second}
		if existing, err := f.store.Create(ctx, r, r.Targets[1:], p); err != nil || existing != "" {
			t.Fatal(existing, err)
		}
		key := "room:" + r.RoomID
		for _, k := range []string{key, "room:lock:" + a, key + ":rejected_by"} {
			if ttl := f.rdb.PTTL(ctx, k).Val(); ttl <= 0 || ttl > p.RingTTL {
				t.Fatal(k, ttl)
			}
		}
		if err := f.rdb.Del(ctx, "room:lock:"+a).Err(); err != nil {
			t.Fatal(err)
		}
		if owner == other.RoomID {
			if err := f.rdb.Set(ctx, "room:lock:"+a, owner, time.Hour).Err(); err != nil {
				t.Fatal(err)
			}
		}
		b := r.Targets[0]
		if res, err := f.store.Answer(ctx, r.RoomID, a, b, false, p); err != nil || !res.First {
			t.Fatal(res, err)
		}
		if f.rdb.Exists(ctx, key+":rejected_by").Val() != 0 {
			t.Fatal("rejection retained")
		}
		keys := []string{key, key + ":answered", "room:lock:" + b}
		if owner == other.RoomID {
			if f.lock(t, a) != owner {
				t.Fatal("replaced newer lock")
			}
		} else {
			if f.lock(t, a) != r.RoomID {
				t.Fatal("missing lock not repaired")
			}
			keys = append(keys, "room:lock:"+a)
		}
		for _, k := range keys {
			if ttl := f.rdb.PTTL(ctx, k).Val(); ttl <= p.RingTTL || ttl > p.AnsweredTTL {
				t.Fatal(k, ttl)
			}
		}
		if existing, err := f.store.Create(ctx, call.Room{Caller: b, RoomID: f.prefix + "blocked"}, nil, p); err != nil || existing != r.RoomID {
			t.Fatal(existing, err)
		}
	}
}

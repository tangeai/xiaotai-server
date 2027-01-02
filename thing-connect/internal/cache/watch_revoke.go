package cache

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"thing-connect/internal/devicewatch"
)

type WatchRevokeQueue struct{ client *redis.Client }

func NewWatchRevokeQueue(client *redis.Client) *WatchRevokeQueue {
	if client == nil {
		panic("watch revocation requires redis")
	}
	return &WatchRevokeQueue{client: client}
}

// Redis TIME is the sole clock for leases, backoff, expiry and backlog age.
// revoked_at is a separate immutable application event timestamp.
const revokeClock = `
local t=redis.call('TIME')
local now=t[1]*1000+math.floor(t[2]/1000)
`

const revokeCleanup = `
local function remove(id)
 redis.call('HDEL','watch_revoke:items',id)
 redis.call('HDEL','watch_revoke:leases',id)
 redis.call('ZREM','watch_revoke:due',id)
 redis.call('ZREM','watch_revoke:age',id)
end
local function archive(kind,value)
 local key='watch_revoke:'..kind
 redis.call('ZADD',key,now,value)
 redis.call('ZREMRANGEBYSCORE',key,'-inf',now-3600000)
 redis.call('ZREMRANGEBYRANK',key,0,-10001)
 redis.call('EXPIRE',key,3600)
 redis.call('HINCRBY','watch_revoke:stats',kind..'_total',1)
end
`

var enqueueRevoke = redis.NewScript(revokeClock + `
local function enqueue(id,reason,stamp,committed)
 if reason=='unbound' then
  local bound=redis.call('GET','watch_revoke:bound:'..id)
  if bound and committed<=bound then return end
 end
 local event={device_id=id,reason=reason,revoked_at=stamp,first_enqueued_ms=now,
              expires_at_ms=now+tonumber(ARGV[1]),attempts=0,version=1}
 local raw=redis.call('HGET','watch_revoke:items',id)
 if raw then
  local old=cjson.decode(raw)
  event.first_enqueued_ms=old.first_enqueued_ms
  event.version=old.version+1
  event.expires_at_ms=math.max(old.expires_at_ms,event.expires_at_ms)
  if stamp<old.revoked_at then
   event.reason=old.reason
   event.revoked_at=old.revoked_at
  end
 end
 redis.call('HSET','watch_revoke:items',id,cjson.encode(event))
 redis.call('HDEL','watch_revoke:leases',id)
 redis.call('ZADD','watch_revoke:due',now,id)
 redis.call('ZADD','watch_revoke:age','NX',event.first_enqueued_ms,id)
 redis.call('HINCRBY','watch_revoke:stats','enqueued_total',1)
end
for i=2,#ARGV,4 do enqueue(ARGV[i],ARGV[i+1],tonumber(ARGV[i+2]),ARGV[i+3]) end
return 1
`)

func (q *WatchRevokeQueue) EnqueueBatch(ctx context.Context, events []devicewatch.RevokeEvent) error {
	if len(events) > devicewatch.RevokeBatchSize {
		return errors.New("watch revoke batch too large")
	}
	args := []any{devicewatch.RevokeWindow.Milliseconds()}
	for _, e := range events {
		if e.DeviceID == "" || e.RevokedAt <= 0 {
			return errors.New("invalid watch revoke event")
		}
		switch e.Reason {
		case devicewatch.Unbound, devicewatch.AccountDisabled, devicewatch.ShareLeft, devicewatch.ShareRevoked:
		default:
			return errors.New("invalid watch revoke reason")
		}
		committed := e.CommittedNS
		if committed == 0 {
			committed = time.Unix(e.RevokedAt, 0).UnixNano()
		}
		args = append(args, e.DeviceID, e.Reason, e.RevokedAt, committed)
	}
	return enqueueRevoke.Run(ctx, q.client, nil, args...).Err()
}

var claimRevoke = redis.NewScript(revokeClock + revokeCleanup + `
local result={}
for _,id in ipairs(redis.call('ZRANGEBYSCORE','watch_revoke:due','-inf',now,'LIMIT',0,ARGV[1])) do
 local raw=redis.call('HGET','watch_revoke:items',id)
 if not raw then
  remove(id)
 else
  local item=cjson.decode(raw)
  if item.expires_at_ms<=now then
   remove(id)
   archive('expired',id..':'..item.revoked_at)
  else
   redis.call('HSET','watch_revoke:leases',id,ARGV[2]..':'..item.version)
   redis.call('ZADD','watch_revoke:due',now+tonumber(ARGV[3]),id)
   table.insert(result,raw)
  end
 end
end
return result
`)

func (q *WatchRevokeQueue) Claim(ctx context.Context, limit int, lease time.Duration) ([]devicewatch.PendingRevoke, error) {
	token := uuid.NewString()
	rows, err := claimRevoke.Run(ctx, q.client, nil, limit, token, lease.Milliseconds()).StringSlice()
	if err != nil {
		return nil, err
	}
	items := make([]devicewatch.PendingRevoke, len(rows))
	for i, raw := range rows {
		if err := json.Unmarshal([]byte(raw), &items[i]); err != nil {
			return nil, err
		}
		items[i].Lease = token + ":" + strconv.FormatInt(items[i].Version, 10)
	}
	return items, nil
}

const checkRevoke = `
local id=ARGV[1]
if redis.call('HGET','watch_revoke:leases',id)~=ARGV[2] then return 0 end
local raw=redis.call('HGET','watch_revoke:items',id)
if not raw then return 0 end
local item=cjson.decode(raw)
if item.version~=tonumber(ARGV[3]) then return 0 end
`

var currentRevoke = redis.NewScript(revokeClock + checkRevoke + `
if item.expires_at_ms<=now then return 0 end
return 1
`)

func (q *WatchRevokeQueue) Current(ctx context.Context, item devicewatch.PendingRevoke) (bool, error) {
	return currentRevoke.Run(ctx, q.client, nil, item.DeviceID, item.Lease, item.Version).Bool()
}

var finishRevoke = redis.NewScript(revokeClock + revokeCleanup + checkRevoke + `
item.attempts=item.attempts+1
if ARGV[4]=='1' then
 remove(id)
 archive('delivered',cjson.encode({device_id=id,reason=item.reason,revoked_at=item.revoked_at,
  first_enqueued_ms=item.first_enqueued_ms,delivered_ms=now,attempts=item.attempts}))
elseif item.expires_at_ms<=now then
 remove(id)
 archive('expired',id..':'..item.revoked_at)
 return 0
else
 redis.call('HSET','watch_revoke:items',id,cjson.encode(item))
 redis.call('HDEL','watch_revoke:leases',id)
 redis.call('ZADD','watch_revoke:due',math.min(item.expires_at_ms,now+tonumber(ARGV[5])),id)
end
return 1
`)

func (q *WatchRevokeQueue) Finish(ctx context.Context, item devicewatch.PendingRevoke, acked bool, delay time.Duration) (bool, error) {
	return finishRevoke.Run(ctx, q.client, nil, item.DeviceID, item.Lease, item.Version, acked, delay.Milliseconds()).Bool()
}

// Remember the rebind for delayed post-commit enqueue calls (the legacy
// unbind publish runs first). Compare decimal nanosecond strings to preserve
// ordering within one second without rounding through Lua doubles.
var cancelUnbound = redis.NewScript(revokeCleanup + `
local id=ARGV[1]
local key='watch_revoke:bound:'..id
local bound=redis.call('GET',key)
if not bound or bound<ARGV[3] then redis.call('SET',key,ARGV[3],'PX',ARGV[4]) end
local raw=redis.call('HGET','watch_revoke:items',id)
if raw then
 local item=cjson.decode(raw)
 if item.reason=='unbound' and item.revoked_at<=tonumber(ARGV[2]) then remove(id) end
end
return 1
`)

func (q *WatchRevokeQueue) CancelUnbound(ctx context.Context, id string, boundAtSec int64) error {
	bound := time.Now()
	if bound.Unix() != boundAtSec {
		bound = time.Unix(boundAtSec, 999999999)
	}
	return cancelUnbound.Run(ctx, q.client, nil, id, boundAtSec, bound.UnixNano(), devicewatch.RevokeWindow.Milliseconds()).Err()
}

var revokeBacklog = redis.NewScript(revokeClock + `
local oldest=redis.call('ZRANGE','watch_revoke:age',0,0,'WITHSCORES')
local stats=redis.call('HMGET','watch_revoke:stats','enqueued_total','delivered_total','expired_total')
for _,key in ipairs({'watch_revoke:delivered','watch_revoke:expired'}) do
 redis.call('ZREMRANGEBYSCORE',key,'-inf',now-3600000)
end
return {redis.call('HLEN','watch_revoke:items'),now-tonumber(oldest[2] or now),stats[1] or 0,stats[2] or 0,stats[3] or 0}
`)

func (q *WatchRevokeQueue) Backlog(ctx context.Context) (devicewatch.RevokeBacklog, error) {
	var b devicewatch.RevokeBacklog
	v, err := revokeBacklog.Run(ctx, q.client, nil).Int64Slice()
	if err != nil {
		return b, err
	}
	b.Pending = v[0]
	b.OldestAge = time.Duration(max(0, v[1])) * time.Millisecond
	b.Enqueued, b.Delivered, b.Expired = v[2], v[3], v[4]
	return b, nil
}

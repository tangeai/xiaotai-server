package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/presence"
)

const connectionPendingKey = "presence:connections:pending"
const connectionPendingSinceKey = "presence:connections:pending_since"

const connectionInflightKey = "presence:connections:inflight"
const reconcileLockKey = "presence:reconcile:lock"

const connectionGapKey = "presence:connections:gap"

// connectionGapClearedKey holds the start (unix ms) of the latest completed
// broker listing that cleared the gap marker.
const connectionGapClearedKey = "presence:connections:gap_cleared"

// PresenceStore uses a dedicated, deadline-aware Redis client. Online values
// retain the public key/format/TTL contract. Pending IP snapshots have no TTL.
// Multi-key scripts require the existing single-endpoint Redis deployment.
type PresenceStore struct {
	onlineUpdates, onlineIgnored, connectionUpdates, connectionIgnored atomic.Int64
	Client                                                             *redis.Client
	legacyCursor                                                       atomic.Uint64 // only used to repair pre-index snapshots
}

type connectionSnapshot struct {
	ClientID string `json:"client_id"`
	IP       string `json:"ip"`
	AtMS     int64  `json:"at_ms"`
}

func connectionJSON(o presence.Observation) string {
	data, _ := json.Marshal(connectionSnapshot{ClientID: o.ClientID, IP: o.IP, AtMS: o.ConnectedAt.UnixMilli()})
	return string(data)
}

// writePresence only moves an online expiry forward, so retries, reordering
// and concurrent Device instances cannot shorten a newer observation. PTTL
// keeps the comparison compatible with Redis 6.
var writePresence = redis.NewScript(`
local exp=tonumber(ARGV[2])
local now=tonumber(ARGV[6])
local result=2
if exp>now then
 local ttl=redis.call('PTTL',KEYS[1])
 if ttl<0 or now+ttl<exp then
  redis.call('SET',KEYS[1],ARGV[1])
  redis.call('PEXPIREAT',KEYS[1],exp)
  result=1
 end
end
if ARGV[3]~='' then
 local old=redis.call('HGET',KEYS[2],ARGV[3])
 if not old or cjson.decode(old).at_ms<tonumber(ARGV[5]) then
  redis.call('HSET',KEYS[2],ARGV[3],ARGV[4])
  redis.call('ZADD',KEYS[3],'NX',ARGV[6],ARGV[3])
  result=result+4
 else
  result=result+8
 end
end
return result`)

// Metrics counts only acknowledged script results, not writes whose reply was lost.
// Ignored observations include equal, older and expired observations.
func (s *PresenceStore) Metrics() map[string]int64 {
	return map[string]int64{"presence_online_updates_total": s.onlineUpdates.Load(), "presence_online_ignored_total": s.onlineIgnored.Load(), "presence_connection_updates_total": s.connectionUpdates.Load(), "presence_connection_ignored_total": s.connectionIgnored.Load()}
}

func (s *PresenceStore) Project(ctx context.Context, batch []presence.Observation) error {
	if len(batch) == 0 {
		return s.Client.Ping(ctx).Err()
	}
	err := s.project(ctx, batch)
	if err != nil && redis.HasErrorPrefix(err, "NOSCRIPT") {
		// A restarted or failed-over Redis loses its script cache. Replaying
		// the batch is safe because every write is monotonic.
		if err := writePresence.Load(ctx, s.Client).Err(); err != nil {
			return err
		}
		err = s.project(ctx, batch)
	}
	return err
}

func (s *PresenceStore) project(ctx context.Context, batch []presence.Observation) error {
	now := time.Now().UnixMilli()
	pipe := s.Client.Pipeline()
	commands := make([]*redis.Cmd, 0, len(batch))
	for _, o := range batch {
		// Unversioned SYS disconnects cannot safely delete a current connection.
		// Heartbeat expiration is authoritative; late disconnects are harmless.
		if o.Offline {
			continue
		}
		pendingID, snapshot := "", ""
		if o.IP != "" {
			pendingID, snapshot = o.ClientID, connectionJSON(o)
		}
		commands = append(commands, writePresence.EvalSha(ctx, pipe, []string{"online:" + o.ClientID, connectionPendingKey, connectionPendingSinceKey}, o.At.UTC().Format(time.RFC3339Nano), o.ExpiresAt.UnixMilli(), pendingID, snapshot, o.ConnectedAt.UnixMilli(), now))
	}
	if pipe.Len() == 0 {
		return nil
	}
	_, err := pipe.Exec(ctx)
	for _, command := range commands {
		if result, readErr := command.Int64(); readErr == nil {
			if result&1 != 0 {
				s.onlineUpdates.Add(1)
			}
			if result&2 != 0 {
				s.onlineIgnored.Add(1)
			}
			if result&4 != 0 {
				s.connectionUpdates.Add(1)
			}
			if result&8 != 0 {
				s.connectionIgnored.Add(1)
			}
		}
	}
	return err
}

// Repair at most one scan page per claim on upgrades from pre-index writers.
// Claiming itself always starts from the oldest indexed snapshot. The active
// lease count bounds the number of occupied positions we may need to skip.
var claimConnections = redis.NewScript(`
local limit = tonumber(ARGV[1])
local cursor = '0'
if redis.call('HLEN',KEYS[1]) > redis.call('ZCARD',KEYS[2]) then
 local page = redis.call('HSCAN',KEYS[1],ARGV[2],'COUNT',limit)
 cursor = page[1]
 for i=1,#page[2],2 do
  redis.call('ZADD',KEYS[2],'NX',cjson.decode(page[2][i+1]).at_ms,page[2][i])
 end
end
local clock = redis.call('TIME')
-- Keep sub-millisecond precision so a released, updated snapshot can
-- receive a distinct lease even when reclaimed in the same millisecond.
local now = clock[1]*1000 + clock[2]/1000
redis.call('ZREMRANGEBYSCORE',KEYS[3],'-inf',string.format("%.3f",now))
local deadline = string.format("%.3f",now + tonumber(ARGV[3]))
local rows = {cursor,''}
local last = redis.call('ZCARD',KEYS[3]) + limit - 1
for _,id in ipairs(redis.call('ZRANGE',KEYS[2],0,last)) do
 if not redis.call('ZSCORE',KEYS[3],id) then
  local snapshot = redis.call('HGET',KEYS[1],id)
  if snapshot then
   redis.call('ZADD',KEYS[3],deadline,id)
   if #rows == 2 then rows[2] = redis.call('ZSCORE',KEYS[3],id) end
   table.insert(rows,id)
   table.insert(rows,snapshot)
   if #rows == 2+2*limit then break end
  else
   redis.call('ZREM',KEYS[2],id)
  end
 end
end
return rows`)

var connectionKeys = []string{connectionPendingKey, connectionPendingSinceKey, connectionInflightKey}

func (s *PresenceStore) ClaimPending(ctx context.Context) (presence.ConnectionClaim, error) {
	rows, err := claimConnections.Run(ctx, s.Client, connectionKeys, presence.BatchSize, s.legacyCursor.Load(), presence.ConnectionClaimLease.Milliseconds()).StringSlice()
	if err != nil {
		return presence.ConnectionClaim{}, err
	}
	cursor, err := strconv.ParseUint(rows[0], 10, 64)
	if err != nil {
		return presence.ConnectionClaim{}, err
	}
	s.legacyCursor.Store(cursor)
	claim := presence.ConnectionClaim{Lease: rows[1], Batch: make([]presence.Observation, 0, (len(rows)-2)/2)}
	for i := 2; i < len(rows); i += 2 {
		var v connectionSnapshot
		if err := json.Unmarshal([]byte(rows[i+1]), &v); err != nil {
			return presence.ConnectionClaim{}, fmt.Errorf("presence: invalid pending snapshot: %w", err)
		}
		if v.ClientID != rows[i] || v.IP == "" || v.AtMS <= 0 {
			return presence.ConnectionClaim{}, fmt.Errorf("presence: invalid pending snapshot fields")
		}
		claim.Batch = append(claim.Batch, presence.Observation{ClientID: v.ClientID, IP: v.IP, ConnectedAt: time.UnixMilli(v.AtMS).UTC()})
	}
	return claim, nil
}

// A takeover necessarily has a later deadline, even when the snapshot is
// identical. An expired worker must not release its successor's lease.
var ackConnections = redis.NewScript(`
for i=2,#ARGV,2 do
 local id = ARGV[i]
 if redis.call('ZSCORE',KEYS[3],id) == ARGV[1] then
  redis.call('ZREM',KEYS[3],id)
  if redis.call('HGET',KEYS[1],id) == ARGV[i+1] then
   redis.call('HDEL',KEYS[1],id)
   redis.call('ZREM',KEYS[2],id)
  end
 end
end
return 1`)

func (s *PresenceStore) Ack(ctx context.Context, claim presence.ConnectionClaim) error {
	args := make([]any, 1, 1+2*len(claim.Batch))
	args[0] = claim.Lease
	for _, o := range claim.Batch {
		args = append(args, o.ClientID, connectionJSON(o))
	}
	return ackConnections.Run(ctx, s.Client, connectionKeys, args...).Err()
}

// MarkGap records the latest loss time. Legacy markers hold "1", which
// ClearGap treats as older than any reconciliation. A loss older than the
// start of the latest completed listing (from any instance) is already
// resolved, so a late write cannot resurrect a cleared marker.
func (s *PresenceStore) MarkGap(ctx context.Context, lostAt time.Time) error {
	return s.Client.Eval(ctx, `
local lost = tonumber(ARGV[1])
local covered = tonumber(redis.call('GET', KEYS[2])) or 0
if lost < covered then return 0 end
local previous = tonumber(redis.call('GET', KEYS[1])) or 0
if previous < lost then redis.call('SET', KEYS[1], ARGV[1]) end
return 1`, []string{connectionGapKey, connectionGapClearedKey}, lostAt.UnixMilli()).Err()
}

func (s *PresenceStore) TryAcquireReconcileLock(ctx context.Context, owner string, ttl time.Duration) (bool, error) {
	return s.Client.SetNX(ctx, reconcileLockKey, owner, ttl).Result()
}

func (s *PresenceStore) RenewReconcileLock(ctx context.Context, owner string, ttl time.Duration) error {
	return s.Client.Eval(ctx, `
if redis.call('GET',KEYS[1])~=ARGV[1] then return redis.error_reply('reconcile lease lost') end
return redis.call('PEXPIRE',KEYS[1],ARGV[2])`, []string{reconcileLockKey}, owner, ttl.Milliseconds()).Err()
}

func (s *PresenceStore) ReleaseReconcileLock(ctx context.Context, owner string) error {
	return s.Client.Eval(ctx, `
if redis.call('GET',KEYS[1])==ARGV[1] then return redis.call('DEL',KEYS[1]) end
return 0`, []string{reconcileLockKey}, owner).Err()
}

func (s *PresenceStore) ReconcileBoundary(ctx context.Context) (time.Time, error) {
	ms, err := s.Client.Get(ctx, connectionGapClearedKey).Int64()
	if errors.Is(err, redis.Nil) {
		return time.Time{}, nil
	}
	return time.UnixMilli(ms), err
}

// ClearGap removes the marker only when the loss happened before a completed
// broker listing started; a loss during reconciliation keeps the marker.
func (s *PresenceStore) ClearGap(ctx context.Context, owner string, listedFrom time.Time) error {
	return s.Client.Eval(ctx, `
if redis.call('GET',KEYS[3])~=ARGV[2] then return redis.error_reply('reconcile lease lost') end
local started = tonumber(ARGV[1])
local covered = tonumber(redis.call('GET', KEYS[2])) or 0
if covered < started then redis.call('SET', KEYS[2], ARGV[1]) end
local gap = redis.call('GET', KEYS[1])
if gap and (tonumber(gap) or 0) < started then return redis.call('DEL', KEYS[1]) end
return 0`, []string{connectionGapKey, connectionGapClearedKey, reconcileLockKey}, listedFrom.UnixMilli(), owner).Err()
}
func (s *PresenceStore) HasGap(ctx context.Context) (bool, error) {
	n, err := s.Client.Exists(ctx, connectionGapKey).Result()
	return n != 0, err
}

func (s *PresenceStore) Backlog(ctx context.Context) (presence.ConnectionBacklog, error) {
	// One atomic snapshot keeps count and oldest age consistent with enqueue/ack.
	rows, err := s.Client.Eval(ctx, `local n=redis.call('HLEN',KEYS[1]);local oldest=redis.call('ZRANGE',KEYS[2],0,0,'WITHSCORES');return {n,oldest[2] or '0'}`, []string{connectionPendingKey, connectionPendingSinceKey}).Slice()
	if err != nil {
		return presence.ConnectionBacklog{}, err
	}
	count, ok := rows[0].(int64)
	if !ok {
		return presence.ConnectionBacklog{}, fmt.Errorf("presence: invalid backlog count")
	}
	raw, ok := rows[1].(string)
	if !ok {
		return presence.ConnectionBacklog{}, fmt.Errorf("presence: invalid backlog age")
	}
	oldest, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return presence.ConnectionBacklog{}, err
	}
	result := presence.ConnectionBacklog{Pending: count}
	if count > 0 && oldest > 0 {
		result.OldestAt = time.UnixMilli(oldest)
	}
	return result, nil
}

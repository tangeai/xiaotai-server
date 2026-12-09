package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/call"
)

const proofRoomState = `
local state = redis.call('HMGET', KEYS[1], 'status', 'caller', 'answered_by')
if state[1] ~= 'answered' or state[2] ~= ARGV[1] or not state[3] or state[3] == '' then
 return ''
end
local peer = state[3]
`

var issueCallProof = redis.NewScript(proofRoomState + `
if peer ~= ARGV[2] or redis.call('HEXISTS', KEYS[2], 'connection') == 1 then return '' end
local t=redis.call('TIME')
local expires=tonumber(t[1])*1000+math.floor(tonumber(t[2])/1000)+tonumber(ARGV[4])
redis.call('HSET', KEYS[2], 'digest', ARGV[3], 'peer', peer, 'expires_at', expires)
redis.call('PEXPIRE', KEYS[2], ARGV[4])
return peer
`)

var claimCallProof = redis.NewScript(proofRoomState + `
local proof = redis.call('HMGET', KEYS[2], 'digest', 'peer', 'connection','expires_at')
local t=redis.call('TIME')
local now=tonumber(t[1])*1000+math.floor(tonumber(t[2])/1000)
if proof[1] ~= ARGV[2] or proof[2] ~= peer or not proof[4] or tonumber(proof[4]) <= now then return '' end
if proof[3] and proof[3] ~= ARGV[3] then return '' end
redis.call('HSET', KEYS[2], 'connection', ARGV[3])
local roomTTL = redis.call('PTTL',KEYS[1])
if roomTTL > 0 then redis.call('PEXPIRE', KEYS[2], roomTTL) end
return peer
`)

func proofKeys(room string) []string {
	return []string{"room:" + room, "call:connection-proof:" + room}
}

func (s *CallRooms) IssueConnectionProof(ctx context.Context, room, caller, callee, digest string, ttl time.Duration) error {
	value, err := issueCallProof.Run(ctx, s.client, proofKeys(room), caller, callee, digest, ttl.Milliseconds()).Text()
	if err == nil && value == "" {
		return call.ErrForbidden
	}
	return err
}

func (s *CallRooms) ClaimConnectionProof(ctx context.Context, room, caller, connection, digest string) (string, error) {
	value, err := claimCallProof.Run(ctx, s.client, proofKeys(room), caller, digest, connection).Text()
	if err == nil && value == "" {
		return "", call.ErrForbidden
	}
	return value, err
}

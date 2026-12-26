// Package sendquota applies all fixed windows in one Redis operation.
package sendquota

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/sendlimit"
)

// Never refresh an existing window. If multiple buckets block the request,
// report the longest wait so the next request can pass all of them.
var admit = redis.NewScript(`
local wait=0
for i,key in ipairs(KEYS) do
 local count=redis.call('GET',key)
 if count then
  local ttl=redis.call('PTTL',key)
  if not string.match(count,'^[1-9]%d*$') then return redis.error_reply('invalid send counter') end
  -- Repair only legacy counters with no expiry, never renew a live TTL.
  if ttl == -1 then
   ttl=tonumber(ARGV[2*i])
   redis.call('PEXPIRE',key,ttl)
  end
  if tonumber(count)>=tonumber(ARGV[2*i-1]) then wait=math.max(wait,ttl,1) end
 end
end
if wait>0 then return wait end
for i,key in ipairs(KEYS) do
 if redis.call('INCR',key)==1 then redis.call('PEXPIRE',key,ARGV[2*i]) end
end
return 0`)

func Reserve(ctx context.Context, client *redis.Client, prefix, target, ip, cooldown string, p sendlimit.Policy) (time.Duration, error) {
	const day = 86400000
	keys := []string{
		prefix + target, prefix + ip, cooldown,
		prefix + "day:" + target, prefix + "day:" + ip,
		prefix + "global:minute", prefix + "global:day",
	}
	wait, err := admit.Run(ctx, client, keys,
		p.Target, p.Window.Milliseconds(), p.IP, p.Window.Milliseconds(),
		1, p.Cooldown.Milliseconds(),
		p.TargetDay, day, p.IPDay, day,
		p.Minute, 60000, p.Day, day,
	).Int64()
	return time.Duration(wait) * time.Millisecond, err
}

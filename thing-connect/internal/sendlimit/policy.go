// Package sendlimit defines shared admission policies for public verification codes.
package sendlimit

import (
	"encoding/json"
	"errors"
	"time"
)

const (
	EmailDefault = `{"window":"15m","max_per_email":5,"max_per_ip":20,"cooldown":"60s","max_per_target_day":10,"max_per_ip_day":200,"max_per_minute":30,"max_per_day":2000}`
	SMSDefault   = `{"window":"15m","max_per_phone":5,"max_per_ip":20,"cooldown":"60s","max_per_target_day":10,"max_per_ip_day":200,"max_per_minute":20,"max_per_day":1000}`
)

type Policy struct {
	Window, Cooldown                          time.Duration
	Target, IP, TargetDay, IPDay, Minute, Day int
}

func Email(raw json.RawMessage) (Policy, error) { return parse(raw, EmailDefault, "max_per_email") }
func SMS(raw json.RawMessage) (Policy, error)   { return parse(raw, SMSDefault, "max_per_phone") }

// Only the three original fields are mandatory. Explicit nulls must not inherit defaults.
func parse(raw json.RawMessage, defaults, target string) (Policy, error) {
	var fields, values map[string]json.RawMessage
	invalid := errors.New("请填写完整的发送限频配置，时长至少 1ms，次数必须为正整数")
	if json.Unmarshal(raw, &fields) != nil || json.Unmarshal([]byte(defaults), &values) != nil || fields["window"] == nil || fields[target] == nil || fields["max_per_ip"] == nil {
		return Policy{}, invalid
	}
	for k, v := range fields {
		if _, ok := values[k]; !ok {
			return Policy{}, invalid
		}
		values[k] = v
	}
	var p Policy
	for k, n := range map[string]*int{target: &p.Target, "max_per_ip": &p.IP, "max_per_target_day": &p.TargetDay, "max_per_ip_day": &p.IPDay, "max_per_minute": &p.Minute, "max_per_day": &p.Day} {
		if json.Unmarshal(values[k], n) != nil || *n <= 0 || *n > 2147483647 {
			return Policy{}, invalid
		}
	}
	for k, d := range map[string]*time.Duration{"window": &p.Window, "cooldown": &p.Cooldown} {
		var s string
		if json.Unmarshal(values[k], &s) != nil {
			return Policy{}, invalid
		}
		duration, err := time.ParseDuration(s)
		if err != nil || duration < time.Millisecond || duration%time.Millisecond != 0 {
			return Policy{}, invalid
		}
		*d = duration
	}
	return p, nil
}

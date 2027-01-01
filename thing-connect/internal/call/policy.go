package call

import (
	"encoding/json"
	"errors"
	"math"
	"time"
)

type RoomPolicy struct {
	RingTTL, AnsweredTTL, OfflineGrace, ReapInterval time.Duration
}

func DefaultRoomPolicy() RoomPolicy {
	return RoomPolicy{RingTTL: 90 * time.Second, AnsweredTTL: 12 * time.Hour, OfflineGrace: 60 * time.Second, ReapInterval: 5 * time.Second}
}

func ParseRoomPolicy(raw []byte) (RoomPolicy, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields["room_ttl_hours"] == nil {
		return RoomPolicy{}, errors.New("请设置通话保留小时数")
	}
	p := DefaultRoomPolicy()
	hours, ring, grace := int(p.AnsweredTTL/time.Hour), int(p.RingTTL/time.Second), int(p.OfflineGrace/time.Second)
	allowed := map[string]*int{"room_ttl_hours": &hours, "ring_ttl_seconds": &ring, "offline_grace_seconds": &grace}
	for key, v := range fields {
		dst := allowed[key]
		if dst == nil || string(v) == "null" || json.Unmarshal(v, dst) != nil {
			return RoomPolicy{}, errors.New("请检查房间策略字段并填写整数")
		}
	}
	return NewRoomPolicy(hours, ring, grace)
}

func NewRoomPolicy(hours, ring, grace int) (RoomPolicy, error) {
	if hours < 1 || int64(hours) > math.MaxInt64/int64(time.Hour) {
		return RoomPolicy{}, errors.New("通话保留时间至少为 1 小时且不能超出时长范围")
	}
	if ring < 15 || ring > 600 || int64(ring) >= int64(hours)*3600 {
		return RoomPolicy{}, errors.New("振铃时间须为 15–600 秒且短于通话保留时间")
	}
	if grace != 0 && (grace < 15 || grace > 3600) {
		return RoomPolicy{}, errors.New("离线宽限期须为 0 或 15–3600 秒")
	}
	p := DefaultRoomPolicy()
	p.AnsweredTTL = time.Duration(hours) * time.Hour
	p.RingTTL = time.Duration(ring) * time.Second
	p.OfflineGrace = time.Duration(grace) * time.Second
	return p, nil
}

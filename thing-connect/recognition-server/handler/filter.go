package handler

import (
	"net/url"
	"regexp"
	"strconv"
	"time"

	r "thing-connect/internal/recognition"
)

var recordTimePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

var validRecordStatuses = map[string]bool{
	"":               true,
	"queued":         true,
	"processing":     true,
	"succeeded":      true,
	"partial_failed": true,
	"failed":         true,
	"unknown":        true,
	"cancelled":      true,
}

func parseRecordFilter(rawQuery string) (r.RecordFilter, error) {
	var f r.RecordFilter
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return f, r.ErrInvalid
	}
	for _, k := range []string{"cursor", "device_id", "pipeline", "scheme_id", "status", "min_duration_ms", "max_duration_ms", "start_time", "end_time"} {
		if len(q[k]) > 1 {
			return f, r.ErrInvalid
		}
	}
	f.DeviceID = q.Get("device_id")
	f.Pipeline = q.Get("pipeline")
	f.SchemeID = q.Get("scheme_id")
	f.Status = q.Get("status")
	if !validRecordStatuses[f.Status] {
		return f, r.ErrInvalid
	}
	if q.Has("cursor") && q.Get("cursor") != "" {
		f.Cursor, err = strconv.ParseInt(q.Get("cursor"), 10, 64)
		if err != nil || f.Cursor < 0 {
			return f, r.ErrInvalid
		}
	}
	for name, dest := range map[string]**int64{"min_duration_ms": &f.MinDurationMS, "max_duration_ms": &f.MaxDurationMS} {
		if !q.Has(name) || q.Get(name) == "" {
			continue
		}
		v, e := strconv.ParseInt(q.Get(name), 10, 64)
		if e != nil || v < 0 {
			return f, r.ErrInvalid
		}
		*dest = &v
	}
	for name, dest := range map[string]**time.Time{"start_time": &f.StartTime, "end_time": &f.EndTime} {
		if !q.Has(name) || q.Get(name) == "" {
			continue
		}
		value := q.Get(name)
		if !recordTimePattern.MatchString(value) {
			return f, r.ErrInvalid
		}
		v, e := time.Parse(time.RFC3339Nano, value)
		if e != nil {
			return f, r.ErrInvalid
		}
		*dest = &v
	}
	return f, nil
}

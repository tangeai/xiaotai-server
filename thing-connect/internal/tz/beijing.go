// Package tz defines the fixed UTC+8 calendar used for reports and quotas.
package tz

import "time"

const BeijingOffsetSeconds = 8 * 3600

var Beijing = time.FixedZone("Asia/Shanghai", BeijingOffsetSeconds)

func BeijingDayIndex(t time.Time) int64 {
	return (t.Unix() + BeijingOffsetSeconds) / 86400
}

func StartOfBeijingDay(t time.Time) time.Time {
	t = t.In(Beijing)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, Beijing)
}

func StartOfBeijingWeek(t time.Time) time.Time {
	day := StartOfBeijingDay(t)
	return day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
}

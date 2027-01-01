package tz

import (
	"testing"
	"time"
)

func TestBeijingCalendar(t *testing.T) {
	monday := time.Date(2037, 2, 2, 0, 0, 0, 0, Beijing)
	before := monday.Add(-time.Nanosecond).UTC()
	if StartOfBeijingWeek(monday.UTC()) != monday || StartOfBeijingWeek(before) != monday.AddDate(0, 0, -7) || StartOfBeijingDay(before) != monday.AddDate(0, 0, -1) || BeijingDayIndex(monday) != BeijingDayIndex(before)+1 {
		t.Fatal("Beijing midnight")
	}
}

package admincache

import (
	"context"
	"testing"
	"time"

	"thing-connect/internal/testenv"
	"thing-connect/internal/tz"
)

func TestActivityWindows(t *testing.T) {
	ctx := context.Background()
	client := testenv.OpenRedisOrSkip(t, testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml"))
	defer client.Close()
	reader := NewActivityReader(client)
	d := time.Date(2011, 12, 1, 0, 0, 0, 0, tz.Beijing)
	key := func(delta int) string {
		return "thingconnect:admin:stats:hll:dau:user:" + d.AddDate(0, 0, delta).Format(time.DateOnly)
	}
	defer client.Del(ctx, key(-7), key(-6), key(0))
	if v := reader.Activity(ctx, d, 28); v.Users != nil || v.WeeklyUsers != nil {
		t.Fatal(v)
	}
	if v := reader.Activity(ctx, d, 1); v.Users == nil || *v.Users != 0 || v.WeeklyDevices == nil || *v.WeeklyDevices != 0 {
		t.Fatal(v)
	}
	for _, delta := range []int{-7, -6, 0} {
		if err := client.PFAdd(ctx, key(delta), "same", delta).Err(); err != nil {
			t.Fatal(err)
		}
	}
	v := reader.Activity(ctx, d, 28)
	if v.Users == nil || *v.Users != 2 || v.WeeklyUsers == nil || *v.WeeklyUsers != 3 || v.Logins != nil {
		t.Fatal(v)
	}
	for _, age := range []int{29, 30, 35} {
		v := reader.Activity(ctx, d, age)
		if v.Users == nil || *v.Users != 2 || v.WeeklyUsers != nil || v.WeeklyDevices != nil || v.WeeklyLogins != nil {
			t.Fatal(age, v)
		}
	}
	bad := "thingconnect:admin:stats:hll:dau:device:" + d.Format(time.DateOnly)
	defer client.Del(ctx, bad)
	if err := client.Set(ctx, bad, "not an HLL", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if v := reader.Activity(ctx, d, 1); v.Users != nil || v.WeeklyUsers != nil || v.Logins != nil || v.Devices != nil {
		t.Fatal("partial pipeline sample", v)
	}
	offline := testenv.OpenRedisOrSkip(t, testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml"))
	if err := offline.Close(); err != nil {
		t.Fatal(err)
	}
	if v := NewActivityReader(offline).Activity(ctx, d, 1); v.Users != nil || v.WeeklyUsers != nil {
		t.Fatal(v)
	}
}

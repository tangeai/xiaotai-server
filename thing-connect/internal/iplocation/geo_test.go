package iplocation

import (
	"testing"
	"thing-connect/internal/admin"
)

func TestGeoDivisions(t *testing.T) {
	if len(divisions) != 34 {
		t.Fatal(len(divisions))
	}
	for _, row := range divisions {
		if p := domestic(row[0]); p.Province != row[0] || len(row) > 1 && p.City != "" {
			t.Fatal(p)
		}
		for _, name := range row[1:] {
			if p := domestic(row[0] + name + "某区"); p.City != name {
				t.Fatal(name, p)
			}
		}
	}
	for _, tc := range []struct {
		l    admin.IPLocation
		want admin.GeoPlace
	}{
		{admin.IPLocation{Region: "广东省深圳市南山区", Country: "美国"}, admin.GeoPlace{Province: "广东省", City: "深圳市"}},
		{admin.IPLocation{Region: "广西壮族自治区", Province: "广西", City: "南宁"}, admin.GeoPlace{Province: "广西壮族自治区", City: "南宁市"}},
		{admin.IPLocation{Region: "中国香港九龙"}, admin.GeoPlace{Province: "香港特别行政区", City: "香港特别行政区"}},
		{admin.IPLocation{Country: "美国", Province: "加利福尼亚州"}, admin.GeoPlace{Country: "美国"}},
		{admin.IPLocation{Region: "北京市朝阳区"}, admin.GeoPlace{Province: "北京市", City: "北京市"}},
	} {
		if got := normalize(tc.l); got != tc.want {
			t.Errorf("%+v got %+v", tc, got)
		}
	}
	r := new(Reader)
	for _, ip := range []string{"", "127.0.0.1", "::1", "10.0.1.1", "203.0.113.1", "8.8.8.8", "2001:db8::1"} {
		if r.Available() || r.Locate(ip) != (admin.GeoPlace{}) {
			t.Fatal(ip)
		}
	}
}

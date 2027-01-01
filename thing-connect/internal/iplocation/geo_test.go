package iplocation

import (
	"strings"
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

func TestPrefectureAliases(t *testing.T) {
	for raw, want := range map[string]string{
		"新疆巴州": "巴音郭楞蒙古自治州", "新疆博州": "博尔塔拉蒙古自治州", "新疆克州": "克孜勒苏柯尔克孜自治州", "广东省深圳广州市": "",
		"云南省大理州": "大理白族自治州", "湖北省恩施州": "恩施土家族苗族自治州", "吉林省延边州": "延边朝鲜族自治州", "新疆喀什": "喀什地区", "黑龙江省大兴安岭": "大兴安岭地区",
		"广西自治区南宁市": "南宁市", "新疆自治区乌鲁木齐市": "乌鲁木齐市", "宁夏自治区银川市": "银川市", "广东省深圳南山区": "深圳市", "广东省惠州博罗县": "惠州市",
		"青海省海南州": "海南藏族自治州", "海南省海口市": "海口市", "湖北省大理州": "", "广东省中山大学": "", "广东省深圳电信": "", "广东省深圳区": "", "新疆自治区": "", "云南省大理石厂": "", "黑龙江省大兴安岭林业局": "",
	} {
		if got := domestic(raw); got.City != want {
			t.Errorf("%s = %+v, want %s", raw, got, want)
		}
	}
	for _, tc := range []struct{ province, city, want string }{{"云南", "大理", "大理白族自治州"}, {"新疆", "喀什", "喀什地区"}, {"广东", "大理", ""}} {
		if p := normalize(admin.IPLocation{Province: tc.province, City: tc.city}); p.City != tc.want {
			t.Error(tc, p)
		}
	}
	if p := normalize(admin.IPLocation{Region: "广东省", Province: "云南", City: "大理"}); p.Province != "广东省" || p.City != "" {
		t.Fatal(p)
	}
	var states, regions int
	for province, rules := range prefectures {
		for _, r := range rules {
			if !r.short || strings.HasSuffix(r.prefix, "州") {
				continue
			}
			switch {
			case strings.HasSuffix(r.name, "自治州"):
				states++
				if domestic(province+r.prefix+"州").City != r.name {
					t.Fatal(r)
				}
			case strings.HasSuffix(r.name, "地区"):
				regions++
			default:
				continue
			}
			if domestic(province+r.prefix).City != r.name {
				t.Fatal(r)
			}
		}
	}
	if states != 30 || regions != 7 {
		t.Fatal(states, regions)
	}
}

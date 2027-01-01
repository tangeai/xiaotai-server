package iplocation

import (
	"net/netip"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"thing-connect/internal/admin"
)

func (r *Reader) Available() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.city != nil || r.qq != nil
}

var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2001:2::/48"), netip.MustParsePrefix("3fff::/20"),
}

func (r *Reader) Locate(value string) admin.GeoPlace {
	ip, err := netip.ParseAddr(strings.TrimSpace(value))
	ip = ip.Unmap()
	if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return admin.GeoPlace{}
	}
	for _, prefix := range reserved {
		if prefix.Contains(ip) {
			return admin.GeoPlace{}
		}
	}
	return normalize(r.lookup(ip.String(), true))
}

var countries = func() []string {
	var names []string
	for _, r := range language.Supported.Regions() {
		if r.IsCountry() && r.String() != "CN" && r.String() != "TW" && r.String() != "HK" && r.String() != "MO" {
			if name := display.Chinese.Regions().Name(r); hasChinese(name) {
				names = append(names, name)
			}
		}
	}
	return names
}()

func normalize(l admin.IPLocation) admin.GeoPlace {
	qq := domestic(l.Region)
	fallback := domestic(l.Province)
	if fallback.Province == "" {
		fallback = domestic(l.Country)
	}
	if qq.Province != "" {
		if qq.City != "" || qq.Province != fallback.Province {
			return qq
		}
		fallback = qq
	}
	if fallback.Province != "" {
		if fallback.City == "" && l.City != "" {
			return domestic(fallback.Province + l.City)
		}
		return fallback
	}
	for _, raw := range []string{l.Country, l.Region} {
		var best string
		for _, name := range countries {
			if len(name) > len(best) && strings.HasPrefix(raw, name) {
				best = name
			}
		}
		if best != "" {
			return admin.GeoPlace{Country: best}
		}
	}
	return admin.GeoPlace{}
}

func domestic(raw string) admin.GeoPlace {
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "中国"))
	for _, row := range divisions {
		p := row[0]
		short := strings.TrimRight(p, "省市")
		switch p {
		case "广西壮族自治区", "宁夏回族自治区", "新疆维吾尔自治区", "香港特别行政区", "澳门特别行政区":
			short = string([]rune(p)[:2])
		case "内蒙古自治区", "西藏自治区":
			short = strings.TrimSuffix(p, "自治区")
		}
		if !strings.HasPrefix(raw, short) {
			continue
		}
		result := admin.GeoPlace{Province: p}
		if len(row) == 1 {
			result.City = p
			return result
		}
		rest, full := strings.CutPrefix(raw, p)
		if !full {
			rest = strings.TrimPrefix(raw, short)
		}
		rest = strings.TrimSpace(rest)
		for _, city := range row[1:] {
			if strings.HasPrefix(rest, city) || strings.TrimSuffix(city, "市") == rest {
				result.City = city
				break
			}
		}
		return result
	}
	return admin.GeoPlace{}
}

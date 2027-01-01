package iplocation

import (
	"net/netip"
	"sort"
	"strings"
	"unicode"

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

// Prefecture abbreviations omit ethnicity. Keep the alternatives scoped to
// their province, including short forms used in offline address databases.
var prefectures = func() map[string][]placeRule {
	byProvince := make(map[string][]placeRule)
	compact := map[string]string{"博尔塔拉": "博州", "巴音郭楞": "巴州", "克孜勒苏": "克州"}
	stems := strings.Fields("延边 恩施 湘西 阿坝 甘孜 凉山 黔西南 黔东南 黔南 楚雄 红河 文山 西双版纳 大理 德宏 怒江 迪庆 临夏 甘南 海北 黄南 海南 果洛 玉树 海西 昌吉 博尔塔拉 巴音郭楞 克孜勒苏 伊犁")
	for _, row := range divisions {
		var rules []placeRule
		for _, name := range row[1:] {
			rules = append(rules, placeRule{name, name, false})
			switch {
			case strings.HasSuffix(name, "自治州"):
				for _, stem := range stems {
					if strings.HasPrefix(name, stem) {
						if alias := compact[stem]; alias != "" {
							rules = append(rules, placeRule{alias, name, true})
						}
						rules = append(rules, placeRule{stem + "州", name, false}, placeRule{stem + "自治州", name, false}, placeRule{stem, name, true})
						break
					}
				}
			case strings.HasSuffix(name, "地区"):
				rules = append(rules, placeRule{strings.TrimSuffix(name, "地区"), name, true})
			case strings.HasSuffix(name, "市"):
				rules = append(rules, placeRule{strings.TrimSuffix(name, "市"), name, true})
			}
		}
		sort.SliceStable(rules, func(i, j int) bool { return len(rules[i].prefix) > len(rules[j].prefix) })
		byProvince[row[0]] = rules
	}
	return byProvince
}()

type placeRule struct {
	prefix, name string
	short        bool
}

// A bare stem must end the name or lead directly into a district/county.
func districtSuffix(s string) bool {
	if s == "" {
		return true
	}
	for _, suffix := range []string{"区", "县", "旗"} {
		if stem, ok := strings.CutSuffix(s, suffix); ok && stem != "" && strings.IndexFunc(stem, func(r rune) bool { return !unicode.Is(unicode.Han, r) }) < 0 {
			return true
		}
	}
	return false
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
			if strings.HasSuffix(p, "自治区") {
				rest = strings.TrimPrefix(rest, "自治区")
			}
		}
		rest = strings.TrimSpace(rest)
		for _, rule := range prefectures[p] {
			if tail, ok := strings.CutPrefix(rest, rule.prefix); ok && (!rule.short || districtSuffix(tail)) {
				result.City = rule.name
				break
			}
		}
		return result
	}
	return admin.GeoPlace{}
}

package core

import "strings"

var SourceCategories = []SourceCategory{
	SourceChnroute, SourceChnroute6, SourceChnlist, SourceGfwlist,
	SourceGeoIP, SourceGeoSite, SourceAdlist,
}

func (c SourceCategory) Label() string {
	switch c {
	case SourceChnroute:
		return "中国 IPv4"
	case SourceChnroute6:
		return "中国 IPv6"
	case SourceChnlist:
		return "中国域名"
	case SourceGfwlist:
		return "GFW 域名"
	case SourceGeoIP:
		return "GeoIP"
	case SourceGeoSite:
		return "GeoSite"
	case SourceAdlist:
		return "广告域名"
	default:
		return string(c)
	}
}

func (c SourceCategory) Format() string {
	switch c {
	case SourceChnroute, SourceChnroute6:
		return "cidr"
	case SourceGeoIP:
		return "geoip"
	case SourceGeoSite:
		return "geosite"
	default:
		return "domain"
	}
}

var defaultSources = []Source{
	{Category: SourceChnroute, Name: "Clang.CN", URL: "https://ispip.clang.cn/all_cn.txt", Enabled: true, Format: "IPv4"},
	{Category: SourceChnroute6, Name: "Clang.CN IPv6", URL: "https://ispip.clang.cn/all_cn_ipv6.txt", Enabled: true, Format: "IPv6"},
	{Category: SourceChnlist, Name: "felixonmars/domains.china", URL: "https://cdn.jsdelivr.net/gh/felixonmars/dnsmasq-china-list/accelerated-domains.china.conf", Enabled: true, Format: "域名"},
	{Category: SourceGfwlist, Name: "Loyalsoldier/gfw", URL: "https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/gfw.txt", Enabled: true, Format: "域名"},
	{Category: SourceGeoIP, Name: "Loyalsoldier/geoip", URL: "https://github.com/Loyalsoldier/geoip/releases/latest/download/geoip.dat", Enabled: true, Format: "GeoIP"},
	{Category: SourceGeoSite, Name: "Loyalsoldier/geosite", URL: "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat", Enabled: true, Format: "GeoSite"},
	{Category: SourceAdlist, Name: "anti-AD/domains", URL: "https://anti-ad.net/domains.txt", Enabled: true, Format: "域名"},
}

func DefaultSourceConfig() SourceConfig {
	sources := make([]Source, len(defaultSources))
	copy(sources, defaultSources)
	return SourceConfig{
		Sources:    sources,
		UpdateDays: []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"},
		UpdateTime: "04:00",
		Auto:       true,
	}
}

func (s SourceConfig) ByCategory(category SourceCategory) []Source {
	var out []Source
	for _, source := range s.Sources {
		if source.Category == category {
			out = append(out, source)
		}
	}
	return out
}

func (s SourceConfig) Enabled(category SourceCategory) []Source {
	var out []Source
	for _, source := range s.Sources {
		if source.Category == category && source.Enabled && source.Status == "ready" {
			out = append(out, source)
		}
	}
	return out
}

func (s SourceConfig) Ready() int {
	n := 0
	for _, source := range s.Sources {
		if source.Status == "ready" {
			n++
		}
	}
	return n
}

func (s SourceConfig) Total() int { return len(s.Sources) }

func (s SourceConfig) HasCategory(category SourceCategory) bool {
	return len(s.ByCategory(category)) > 0
}

func NormalizeURL(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "https://") || len(value) > 2048 {
		return "", false
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", false
	}
	return value, true
}

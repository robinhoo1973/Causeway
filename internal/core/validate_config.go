package core

import (
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

func ValidateUpstream(up Upstream) error {
	switch up.Mode {
	case "auto", "always", "direct":
	default:
		return fmt.Errorf("上游模式无效: %q", up.Mode)
	}
	switch strings.ToLower(up.Type) {
	case "http", "socks5":
	default:
		return fmt.Errorf("上游类型只支持 http 或 socks5: %q", up.Type)
	}
	if up.Host != "" {
		if !ValidHost(up.Host) {
			return fmt.Errorf("上游主机无效: %q（只填主机名或 IP，不含协议和端口）", up.Host)
		}
		if up.Port < 1 || up.Port > 65535 {
			return fmt.Errorf("上游端口必须在 1-65535 之间")
		}
	} else if up.Port < 0 || up.Port > 65535 {
		return fmt.Errorf("上游端口必须在 0-65535 之间")
	}
	if up.TimeoutSeconds < 0 || up.TimeoutSeconds > 300 {
		return fmt.Errorf("探测超时必须在 0-300 秒之间")
	}
	if up.IntervalSeconds != 0 && (up.IntervalSeconds < 30 || up.IntervalSeconds > 86400) {
		return fmt.Errorf("探测间隔必须在 30-86400 秒之间")
	}
	if up.ProbeURL != "" {
		u, err := url.Parse(up.ProbeURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("探测 URL 无效: %q", up.ProbeURL)
		}
	}
	if strings.ContainsAny(up.Username+up.Password, "\r\n") {
		return fmt.Errorf("上游凭据不能包含换行")
	}
	return nil
}

func ValidateDNS(d DNSConfig) error {
	switch d.Mode {
	case "hijack", "native", "disabled":
	default:
		return fmt.Errorf("DNS 模式无效: %q", d.Mode)
	}
	if _, err := netip.ParsePrefix(d.TUNAddress); err != nil {
		return fmt.Errorf("TUN 地址必须是 CIDR（如 172.19.0.1/30）: %q", d.TUNAddress)
	}
	if _, err := netip.ParseAddr(d.DNSAddress); err != nil {
		return fmt.Errorf("DNS 地址必须是 IP: %q", d.DNSAddress)
	}
	switch d.Strategy {
	case "", "prefer_ipv4", "prefer_ipv6", "ipv4_only", "ipv6_only":
	default:
		return fmt.Errorf("DNS 策略无效: %q", d.Strategy)
	}
	for _, item := range []struct {
		label string
		up    DNSUpstream
	}{{"国内 DNS", d.Domestic}, {"远端 DNS", d.Remote}, {"Bootstrap DNS", d.Bootstrap}, {"公司 DNS", d.Company}} {
		if !item.up.Enabled || strings.TrimSpace(item.up.Address) == "" {
			continue
		}
		if err := validateDNSUpstream(item.up); err != nil {
			return fmt.Errorf("%s: %w", item.label, err)
		}
	}
	if d.Bootstrap.Enabled && d.Bootstrap.Address != "" && !isIPOrIPPort(d.Bootstrap.Address) {
		return fmt.Errorf("Bootstrap DNS 必须是 IP（用于解析其他上游主机名）")
	}
	return nil
}

func validateDNSUpstream(up DNSUpstream) error {
	address := strings.TrimSpace(up.Address)
	switch strings.ToLower(up.Type) {
	case "https", "h3":
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || !ValidHost(u.Hostname()) {
			return fmt.Errorf("DoH 地址必须是 https:// URL: %q", address)
		}
	case "tls":
		if !validHostPort(strings.TrimPrefix(address, "tls://")) {
			return fmt.Errorf("DoT 地址无效: %q", address)
		}
	case "udp", "tcp", "":
		if !validHostPort(address) {
			return fmt.Errorf("DNS 地址必须是 IP、主机名或 主机:端口: %q", address)
		}
	default:
		return fmt.Errorf("DNS 类型无效: %q", up.Type)
	}
	return nil
}

func isIPOrIPPort(value string) bool {
	if _, err := netip.ParseAddr(value); err == nil {
		return true
	}
	_, err := netip.ParseAddrPort(value)
	return err == nil
}

func validHostPort(value string) bool {
	if isIPOrIPPort(value) || ValidHost(value) {
		return true
	}
	host, port, err := splitHostPortLoose(value)
	if err != nil {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535 && ValidHost(host)
}

func splitHostPortLoose(value string) (string, string, error) {
	index := strings.LastIndex(value, ":")
	if index <= 0 || index == len(value)-1 {
		return "", "", fmt.Errorf("missing port")
	}
	return value[:index], value[index+1:], nil
}

// ValidSourceCategory guards file names derived from Source.Category.
func ValidSourceCategory(category SourceCategory) bool {
	for _, known := range SourceCategories {
		if category == known {
			return true
		}
	}
	return false
}

func ValidateSources(cfg SourceConfig) error {
	for _, source := range cfg.Sources {
		if !ValidSourceCategory(source.Category) {
			return fmt.Errorf("数据源 %q 的类别无效: %q", source.Name, source.Category)
		}
		if source.Enabled {
			if _, ok := NormalizeURL(source.URL); !ok {
				return fmt.Errorf("数据源 %q 只允许 HTTPS URL", source.Name)
			}
		}
	}
	return nil
}

func ValidateSplit(split SplitConfig) error {
	if !split.Mode.Valid() {
		return fmt.Errorf("分流模式无效: %q", split.Mode)
	}
	for _, values := range []map[Action][]string{split.Policy.Domains, split.Policy.IPs, split.Policy.RuleSets} {
		for action := range values {
			if !action.Valid() {
				return fmt.Errorf("策略动作无效: %q", action)
			}
		}
	}
	return nil
}

func ValidateBridge(bridge BridgeConfig) error {
	for mode, policy := range bridge.Policies {
		if !mode.Valid() {
			return fmt.Errorf("网络模式无效: %q", mode)
		}
		for _, exit := range []ExitPolicy{policy.Exit, policy.Unmatched, policy.Fallback} {
			if exit != "" && !exit.Valid() {
				return fmt.Errorf("%s 的出口策略无效: %q", mode, exit)
			}
		}
	}
	return nil
}

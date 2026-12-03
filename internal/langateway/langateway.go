// Package langateway installs the Linux policy-routing rules that send LAN
// client traffic into Causeway's TUN data plane.
package langateway

import (
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"

	"github.com/robinhoo1973/causeway/internal/core"
)

const (
	Mark       = 0x1
	Table      = 1001
	NATTable   = "causeway_lan_nat"
	CoreTable  = "causeway_lan"
	GuardTable = "causeway_lan_guard"
)

type Status struct {
	Enabled             bool     `json:"enabled"`
	Healthy             bool     `json:"healthy"`
	Interfaces          []string `json:"interfaces"`
	CIDRs               []string `json:"cidrs"`
	BypassCIDRs         []string `json:"bypass_cidrs"`
	TUN                 string   `json:"tun"`
	DNSEndpoint         string   `json:"dns_endpoint"`
	NAT                 string   `json:"nat"`
	FailMode            string   `json:"fail_mode"`
	AllowProxyPort      bool     `json:"allow_proxy_port"`
	AvailableInterfaces []string `json:"available_interfaces"`
	RulesInstalled      bool     `json:"rules_installed"`
	IPForward           bool     `json:"ip_forward"`
	LastError           string   `json:"last_error,omitempty"`
}

var interfaceName = regexp.MustCompile(`^[A-Za-z0-9_.:@-]{1,15}$`)

func Validate(cfg core.LANGatewayConfig, dns core.DNSConfig) error {
	if !cfg.Enabled {
		return nil
	}
	if !dns.Enabled || dns.Mode != "hijack" {
		return fmt.Errorf("LAN 网关需要先启用 DNS 接管（TUN）")
	}
	if len(cfg.Interfaces) == 0 {
		return fmt.Errorf("至少选择一个 LAN 接口")
	}
	for _, name := range cfg.Interfaces {
		if !interfaceName.MatchString(name) {
			return fmt.Errorf("无效的接口名: %q", name)
		}
	}
	if len(cfg.CIDRs) == 0 {
		return fmt.Errorf("至少配置一个 LAN CIDR")
	}
	if len(cfg.BypassCIDRs) == 0 {
		return fmt.Errorf("至少配置一个 bypass CIDR")
	}
	for _, cidr := range cfg.CIDRs {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return fmt.Errorf("无效的 LAN CIDR %q: %w", cidr, err)
		}
	}
	for _, cidr := range cfg.BypassCIDRs {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return fmt.Errorf("无效的 bypass CIDR %q: %w", cidr, err)
		}
	}
	switch cfg.NAT {
	case "external", "auto", "none":
	default:
		return fmt.Errorf("NAT 模式必须是 external、auto 或 none")
	}
	switch cfg.FailMode {
	case "open", "closed":
	default:
		return fmt.Errorf("失败模式必须是 open 或 closed")
	}
	if cfg.DNS.Mode != "external" {
		return fmt.Errorf("当前版本仅支持 dns.mode=external")
	}
	if ip := net.ParseIP(cfg.DNS.Endpoint); ip == nil {
		return fmt.Errorf("DNS endpoint 不是合法 IP: %q", cfg.DNS.Endpoint)
	}
	if cfg.DNS.Port < 1 || cfg.DNS.Port > 65535 {
		return fmt.Errorf("DNS 端口必须在 1-65535 之间")
	}
	return nil
}

// Interfaces lists physical/software interfaces suitable as a LAN port.
func Interfaces() []string {
	all, err := net.Interfaces()
	if err != nil {
		return nil
	}
	wan := defaultRouteDevices()
	var names []string
	for _, item := range all {
		name := item.Name
		if item.Flags&net.FlagLoopback != 0 || item.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		if wan[name] {
			continue
		}
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "tun") || strings.HasPrefix(lower, "tap") ||
			strings.HasPrefix(lower, "tailscale") || strings.HasPrefix(lower, "wg") ||
			strings.HasPrefix(lower, "docker") || strings.HasPrefix(lower, "veth") ||
			strings.HasPrefix(lower, "virbr") {
			continue
		}
		if !hasIPv4(item) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func hasIPv4(item net.Interface) bool {
	addrs, err := item.Addrs()
	if err != nil {
		return false
	}
	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && ipnet.IP.To4() != nil {
			return true
		}
	}
	return false
}

func DNSEndpoint(cfg core.LANGatewayConfig) string {
	if cfg.DNS.Endpoint == "" {
		return ""
	}
	return net.JoinHostPort(cfg.DNS.Endpoint, fmt.Sprint(cfg.DNS.Port))
}

func setList(values []string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, "\""+strings.ReplaceAll(value, "\"", "")+"\"")
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

func cidrList(values []string) string {
	return "{ " + strings.Join(values, ", ") + " }"
}

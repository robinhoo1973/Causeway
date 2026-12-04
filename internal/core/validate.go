package core

import (
	"fmt"
	"net/netip"
	"regexp"
)

var hostnameRE = regexp.MustCompile(`^[A-Za-z0-9_](?:[A-Za-z0-9_.-]{0,251}[A-Za-z0-9_])?$`)

// SupportedProtocol reports whether the runtime can build an outbound for protocol.
func SupportedProtocol(protocol string) bool {
	switch protocol {
	case "trojan", "vless", "vmess", "shadowsocks", "hysteria2", "tuic", "socks", "http":
		return true
	default:
		return false
	}
}

// ValidateNodeCredentials checks the per-protocol credential requirements.
func ValidateNodeCredentials(n Node) error {
	switch n.Protocol {
	case "trojan", "hysteria2":
		if n.Password == "" {
			return fmt.Errorf("%s 节点需要密码", n.Protocol)
		}
		// sing-box rejects an obfs type without its password at build time.
		if n.Obfs != "" && n.ObfsPassword == "" {
			return fmt.Errorf("%s 节点启用了 obfs（%s），需要 obfs 密码", n.Protocol, n.Obfs)
		}
	case "vless", "vmess":
		if n.UUID == "" {
			return fmt.Errorf("%s 节点需要 UUID", n.Protocol)
		}
	case "shadowsocks":
		if n.Password == "" || n.Method == "" {
			return fmt.Errorf("shadowsocks 节点需要密码和加密方式")
		}
	case "tuic":
		if n.UUID == "" {
			return fmt.Errorf("tuic 节点需要 UUID")
		}
	case "socks", "http":
	default:
		return fmt.Errorf("不受支持的协议: %s", n.Protocol)
	}
	return nil
}

// ValidHost accepts an IP literal or a DNS hostname without scheme, path or port.
func ValidHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return len(host) <= 253 && hostnameRE.MatchString(host)
}

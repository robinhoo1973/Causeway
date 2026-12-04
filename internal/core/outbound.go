package core

import (
	"fmt"
	"strings"
)

func buildProxyOutbound(node Node, tag, proxyTag string, useProxy, dnsEnabled bool) (map[string]any, error) {
	protocol := strings.ToLower(node.Protocol)
	if protocol == "" {
		protocol = "trojan"
	}
	out := map[string]any{
		"tag": tag, "server": node.Server, "server_port": node.Port,
	}
	switch protocol {
	case "trojan":
		out["type"] = "trojan"
		out["password"] = node.Password
		out["network"] = "tcp"
		out["tls"] = buildTLS(node)
	case "vless":
		if node.UUID == "" {
			return nil, fmt.Errorf("VLESS 缺少 UUID")
		}
		out["type"] = "vless"
		out["uuid"] = node.UUID
		if node.Flow != "" {
			out["flow"] = node.Flow
		}
		if tls := buildTLS(node); tls != nil {
			out["tls"] = tls
		}
		if transport := buildTransport(node); transport != nil {
			out["transport"] = transport
		}
	case "vmess":
		if node.UUID == "" {
			return nil, fmt.Errorf("VMess 缺少 UUID")
		}
		out["type"] = "vmess"
		out["uuid"] = node.UUID
		out["security"] = firstNonEmpty(node.Security, "auto")
		if node.AlterID != 0 {
			out["alter_id"] = node.AlterID
		}
		if tls := buildTLS(node); tls != nil {
			out["tls"] = tls
		}
		if transport := buildTransport(node); transport != nil {
			out["transport"] = transport
		}
	case "shadowsocks":
		out["type"] = "shadowsocks"
		out["method"] = node.Method
		out["password"] = node.Password
		if node.Plugin != "" {
			out["plugin"] = node.Plugin
			out["plugin_opts"] = node.PluginOpts
		}
	case "hysteria2":
		out["type"] = "hysteria2"
		out["password"] = node.Password
		out["tls"] = buildTLS(node)
		if node.Obfs != "" {
			out["obfs"] = map[string]any{"type": node.Obfs, "password": node.ObfsPassword}
		}
	case "tuic":
		out["type"] = "tuic"
		out["uuid"] = node.UUID
		out["password"] = node.Password
		out["congestion_control"] = firstNonEmpty(node.Congestion, "bbr")
		out["tls"] = buildTLS(node)
	case "socks":
		out["type"] = "socks"
		out["version"] = "5"
		if node.Username != "" {
			out["username"] = node.Username
		}
		if node.Password != "" {
			out["password"] = node.Password
		}
	case "http":
		out["type"] = "http"
		if node.Username != "" {
			out["username"] = node.Username
		}
		if node.Password != "" {
			out["password"] = node.Password
		}
	default:
		return nil, fmt.Errorf("sing-box 不支持协议: %s", protocol)
	}
	if dnsEnabled {
		out["domain_resolver"] = "bootstrap"
	}
	if useProxy {
		out["detour"] = proxyTag
	}
	return out, nil
}

func buildTLS(node Node) map[string]any {
	// "none" is how editors spell "no uTLS fingerprint"; it must not turn on TLS.
	fingerprint := node.TLS.Fingerprint
	if fingerprint == "none" {
		fingerprint = ""
	}
	if node.TLS.ServerName == "" && !node.TLS.Reality && len(node.TLS.ALPN) == 0 && fingerprint == "" {
		switch strings.ToLower(node.Protocol) {
		case "shadowsocks", "socks", "http":
			return nil
		}
	}
	tls := map[string]any{"enabled": true}
	if node.TLS.ServerName != "" {
		tls["server_name"] = node.TLS.ServerName
	}
	if node.TLS.Insecure {
		tls["insecure"] = true
	}
	if fingerprint != "" {
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": fingerprint}
	}
	if len(node.TLS.ALPN) > 0 {
		tls["alpn"] = node.TLS.ALPN
	}
	if node.TLS.Reality {
		reality := map[string]any{"enabled": true}
		if node.TLS.PublicKey != "" {
			reality["public_key"] = node.TLS.PublicKey
		}
		if node.TLS.ShortID != "" {
			reality["short_id"] = node.TLS.ShortID
		}
		tls["reality"] = reality
	}
	return tls
}

func buildTransport(node Node) map[string]any {
	switch node.Transport.Type {
	case "", "tcp":
		return nil
	case "ws":
		transport := map[string]any{"type": "ws", "path": firstNonEmpty(node.Transport.Path, "/")}
		if node.Transport.Host != "" {
			transport["headers"] = map[string]any{"Host": node.Transport.Host}
		}
		if node.Transport.EarlyData > 0 {
			transport["max_early_data"] = node.Transport.EarlyData
			transport["early_data_header_name"] = firstNonEmpty(node.Transport.EarlyHeader, "Sec-WebSocket-Protocol")
		}
		return transport
	case "grpc":
		return map[string]any{"type": "grpc", "service_name": node.Transport.ServiceName}
	case "httpupgrade":
		return map[string]any{"type": "httpupgrade", "host": node.Transport.Host, "path": firstNonEmpty(node.Transport.Path, "/")}
	case "http":
		hosts := []string{}
		for _, item := range strings.Split(node.Transport.Host, ",") {
			if item = strings.TrimSpace(item); item != "" {
				hosts = append(hosts, item)
			}
		}
		return map[string]any{"type": "http", "host": hosts, "path": firstNonEmpty(node.Transport.Path, "/")}
	default:
		return nil
	}
}

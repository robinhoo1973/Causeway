package core

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type RuntimeOptions struct {
	StateDir    string
	NetworkMode NetworkMode
}

func BuildRuntimeConfig(cfg *Config, opts RuntimeOptions) (map[string]any, error) {
	if cfg == nil {
		return nil, fmt.Errorf("nil config")
	}
	cfg = cloneConfig(cfg)
	cfg.Normalize()
	if opts.NetworkMode == "" {
		opts.NetworkMode = NetworkOffice
	}
	policy := cfg.Bridge.Policies[opts.NetworkMode]
	if policy.Mode == "" {
		policy = DefaultBridgeConfig().Policies[opts.NetworkMode]
	}
	if opts.StateDir == "" {
		opts.StateDir = "/var/lib/causeway"
	}
	outbounds, proxyTag, trojanTag, err := buildOutbounds(cfg, policy, opts.StateDir)
	if err != nil {
		return nil, err
	}
	ruleSets := localRuleSets(cfg, opts.StateDir)
	routeRules := buildRouteRules(cfg, policy, ruleSets, trojanTag)
	dns := buildDNS(cfg, policy, ruleSets)
	inbounds := buildInbounds(cfg)
	config := map[string]any{
		"log":       map[string]any{"level": "warn", "timestamp": true},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route": map[string]any{
			"auto_detect_interface": true,
			"rules":                 routeRules,
			"final":                 finalOutbound(cfg, policy, trojanTag),
		},
	}
	if dns != nil {
		config["dns"] = dns
		if bootstrap := dnsBootstrapTag(cfg); bootstrap != "" {
			config["route"].(map[string]any)["default_domain_resolver"] = bootstrap
		}
	}
	_ = proxyTag
	return config, nil
}

func cloneConfig(cfg *Config) *Config {
	data, _ := json.Marshal(cfg)
	var out Config
	_ = json.Unmarshal(data, &out)
	return &out
}

func buildInbounds(cfg *Config) []any {
	inbounds := []any{
		map[string]any{
			"type": "mixed", "tag": "local-proxy", "listen": "127.0.0.1", "listen_port": 2080,
		},
	}
	if cfg.DNS.Enabled && cfg.DNS.Mode == "hijack" {
		tun := map[string]any{
			"type": "tun", "tag": "tun-in",
			"address":      []string{cfg.DNS.TUNAddress},
			"auto_route":   true,
			"strict_route": cfg.DNS.StrictRoute,
			"dns_mode":     "hijack",
			"stack":        "mixed",
		}
		if cfg.DNS.DNSAddress != "" {
			tun["dns_address"] = []string{cfg.DNS.DNSAddress}
		}
		inbounds = append(inbounds, tun)
	}
	return inbounds
}

func buildOutbounds(cfg *Config, policy BridgePolicy, stateDir string) ([]any, string, string, error) {
	if cfg.Node.Port < 1 || cfg.Node.Port > 65535 {
		return nil, "", "", fmt.Errorf("invalid node port")
	}
	outbounds := []any{
		map[string]any{"type": "direct", "tag": "direct"},
	}
	proxyTag := "corporate-proxy"
	useProxy := policy.Exit == ExitCompany && cfg.Upstream.Host != "" && cfg.Upstream.Port > 0
	if useProxy {
		upstream := map[string]any{
			"type": "http", "tag": proxyTag,
			"server": cfg.Upstream.Host, "server_port": cfg.Upstream.Port,
		}
		if strings.EqualFold(cfg.Upstream.Type, "socks5") {
			upstream["type"] = "socks"
		}
		if cfg.Upstream.Username != "" {
			upstream["username"] = cfg.Upstream.Username
		}
		if cfg.Upstream.Password != "" {
			upstream["password"] = cfg.Upstream.Password
		}
		if cfg.DNS.Enabled {
			upstream["domain_resolver"] = "bootstrap"
		}
		outbounds = append(outbounds, upstream)
	}
	trojanTag := "trojan-server"
	trojan := map[string]any{
		"type": "trojan", "tag": trojanTag,
		"server": cfg.Node.Server, "server_port": cfg.Node.Port,
		"password": cfg.Node.Password,
		"network":  "tcp",
		"tls":      buildTLS(cfg.Node),
	}
	if cfg.DNS.Enabled {
		trojan["domain_resolver"] = "bootstrap"
	}
	if useProxy {
		trojan["detour"] = proxyTag
	}
	if transport := buildTransport(cfg.Node); transport != nil {
		trojan["transport"] = transport
	}
	outbounds = append(outbounds, trojan)
	return outbounds, proxyTag, trojanTag, nil
}

func buildTLS(node Node) map[string]any {
	tls := map[string]any{"enabled": true}
	if node.TLS.ServerName != "" {
		tls["server_name"] = node.TLS.ServerName
	}
	if node.TLS.Fingerprint != "" && node.TLS.Fingerprint != "none" {
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": node.TLS.Fingerprint}
	}
	if len(node.TLS.ALPN) > 0 {
		tls["alpn"] = node.TLS.ALPN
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

func buildRouteRules(cfg *Config, policy BridgePolicy, ruleSets map[string]string, trojanTag string) []any {
	rules := []any{}
	rules = append(rules, map[string]any{"ip_is_private": true, "action": "route", "outbound": "direct"})
	rules = append(rules, map[string]any{"domain_suffix": []string{".local", ".lan", ".internal", ".localhost"}, "action": "route", "outbound": "direct"})
	if ip := net.ParseIP(cfg.Upstream.Host); ip != nil {
		rules = append(rules, map[string]any{"ip_cidr": []string{ip.String()}, "action": "route", "outbound": "direct"})
	}
	if cfg.Node.Server != "" {
		if ip := net.ParseIP(cfg.Node.Server); ip != nil {
			rules = append(rules, map[string]any{"ip_cidr": []string{ip.String()}, "action": "route", "outbound": "direct"})
		}
	}

	if cfg.Split.Adblock {
		if tag, ok := ruleSets[string(SourceAdlist)]; ok {
			rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "reject", "method": "drop"})
		}
	}
	for _, action := range []Action{ActionBlock, ActionDirect, ActionProxy} {
		domains := cfg.Split.Policy.Domains[action]
		ips := cfg.Split.Policy.IPs[action]
		sets := cfg.Split.Policy.RuleSets[action]
		target := "direct"
		switch action {
		case ActionProxy:
			target = trojanTag
		case ActionBlock:
			target = ""
		}
		if len(domains) > 0 {
			rules = append(rules, actionRule(map[string]any{"domain_suffix": domains}, action, target))
		}
		if len(ips) > 0 {
			rules = append(rules, actionRule(map[string]any{"ip_cidr": ips}, action, target))
		}
		if len(sets) > 0 {
			var refs []string
			for _, name := range sets {
				if tag, ok := ruleSets[name]; ok {
					refs = append(refs, tag)
				}
			}
			if len(refs) > 0 {
				rules = append(rules, actionRule(map[string]any{"rule_set": refs}, action, target))
			}
		}
	}

	mode := cfg.Split.Mode
	switch mode {
	case ModeSmart, ModeOverseas:
		if tag, ok := ruleSets[string(SourceGfwlist)]; ok {
			rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "route", "outbound": trojanTag})
		}
	case ModeTravel:
		if tag, ok := ruleSets[string(SourceChnlist)]; ok {
			rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "route", "outbound": trojanTag})
		}
		if tag, ok := ruleSets[string(SourceChnroute)]; ok {
			rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "route", "outbound": trojanTag})
		}
	}
	if mode == ModeOverseas || mode == ModeSmart {
		if tag, ok := ruleSets[string(SourceChnlist)]; ok {
			rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "route", "outbound": "direct"})
		}
		if tag, ok := ruleSets[string(SourceChnroute)]; ok {
			rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "route", "outbound": "direct"})
		}
	}
	if policy.Exit == ExitBlock {
		rules = append(rules, map[string]any{"action": "reject", "method": "drop"})
	}
	return rules
}

func actionRule(match map[string]any, action Action, target string) map[string]any {
	if action == ActionBlock {
		match["action"] = "reject"
		match["method"] = "drop"
		return match
	}
	match["action"] = "route"
	match["outbound"] = target
	return match
}

func finalOutbound(cfg *Config, policy BridgePolicy, trojanTag string) string {
	if policy.Exit == ExitBlock {
		return "direct"
	}
	switch cfg.Split.Mode {
	case ModeOverseas, ModeGlobal:
		return trojanTag
	case ModeTravel:
		return "direct"
	case ModeDirect:
		return "direct"
	default:
		return "direct"
	}
}

func buildDNS(cfg *Config, policy BridgePolicy, ruleSets map[string]string) map[string]any {
	if !cfg.DNS.Enabled {
		return nil
	}
	servers := []any{}
	add := func(up DNSUpstream) {
		if !up.Enabled || up.Address == "" {
			return
		}
		server := dnsServerObject(up, cfg.DNS.Enabled)
		if server != nil {
			servers = append(servers, server)
		}
	}
	add(cfg.DNS.Domestic)
	add(cfg.DNS.Remote)
	add(cfg.DNS.Bootstrap)
	add(cfg.DNS.Company)
	if len(servers) == 0 {
		return nil
	}
	rules := []any{}
	portalDomains := append([]string{}, policy.PortalDomains...)
	portalDomains = append(portalDomains, ".local", ".lan", ".internal")
	if len(portalDomains) > 0 {
		rules = append(rules, map[string]any{"domain_suffix": portalDomains, "action": "route", "server": "domestic"})
	}
	if tag, ok := ruleSets[string(SourceChnlist)]; ok {
		rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "route", "server": "domestic"})
	}
	if cfg.Split.Adblock {
		if tag, ok := ruleSets[string(SourceAdlist)]; ok {
			rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "reject", "method": "drop"})
		}
	}
	if tag, ok := ruleSets[string(SourceGfwlist)]; ok {
		rules = append(rules, map[string]any{"rule_set": []string{tag}, "action": "route", "server": "remote"})
	}
	final := "remote"
	if policy.DNS == DNSCompany && cfg.DNS.Company.Enabled {
		final = "company"
	}
	if policy.DNS == DNSBlock {
		rules = append(rules, map[string]any{"action": "reject", "method": "drop"})
		final = "remote"
	}
	if policy.DNS == DNSDomestic {
		final = "domestic"
	}
	dns := map[string]any{
		"servers":  servers,
		"rules":    rules,
		"final":    final,
		"strategy": firstNonEmpty(cfg.DNS.Strategy, "prefer_ipv4"),
	}
	if cfg.DNS.FakeIP {
		dns["fakeip"] = map[string]any{
			"enabled": true, "inet4_range": "198.18.0.0/15", "inet6_range": "fc00::/18",
		}
	}
	return dns
}

func dnsServerObject(up DNSUpstream, needResolver bool) map[string]any {
	serverType := strings.ToLower(up.Type)
	address := strings.TrimSpace(up.Address)
	if address == "" {
		return nil
	}
	obj := map[string]any{"type": serverType, "tag": up.Tag}
	if up.Detour != "" {
		obj["detour"] = up.Detour
	}
	if needResolver && up.Tag != "bootstrap" {
		obj["domain_resolver"] = "bootstrap"
	}
	switch serverType {
	case "https", "h3":
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" {
			obj["server"] = strings.TrimPrefix(address, "https://")
			obj["server_port"] = 443
			obj["path"] = "/dns-query"
			return obj
		}
		obj["server"] = u.Hostname()
		obj["server_port"] = 443
		obj["path"] = firstNonEmpty(u.Path, "/dns-query")
		obj["tls"] = map[string]any{"enabled": true, "server_name": u.Hostname()}
	case "tls":
		host := strings.TrimPrefix(address, "tls://")
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		obj["server"] = host
		obj["server_port"] = 853
		obj["tls"] = map[string]any{"enabled": true, "server_name": host}
	default:
		host := address
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		obj["server"] = host
		obj["server_port"] = 53
	}
	return obj
}

func dnsBootstrapTag(cfg *Config) string {
	if cfg.DNS.Bootstrap.Enabled && cfg.DNS.Bootstrap.Address != "" {
		return "bootstrap"
	}
	return ""
}

func localRuleSets(cfg *Config, stateDir string) map[string]string {
	result := map[string]string{}
	for _, source := range cfg.Sources.Sources {
		if !source.Enabled {
			continue
		}
		path := filepath.Join(stateDir, "rulesets", string(source.Category)+".json")
		if _, err := os.Stat(path); err != nil {
			continue
		}
		result[string(source.Category)] = path
	}
	return result
}

func RuleSetDefinitions(cfg *Config, stateDir string) []any {
	defs := []any{}
	for category, path := range localRuleSets(cfg, stateDir) {
		defs = append(defs, map[string]any{
			"type": "local", "tag": category, "format": "source", "path": path,
		})
	}
	return defs
}

func MarshalRuntimeConfig(cfg *Config, opts RuntimeOptions) ([]byte, error) {
	config, err := BuildRuntimeConfig(cfg, opts)
	if err != nil {
		return nil, err
	}
	if defs := RuleSetDefinitions(cfg, opts.StateDir); len(defs) > 0 {
		route, _ := config["route"].(map[string]any)
		if route == nil {
			route = map[string]any{}
			config["route"] = route
		}
		route["rule_set"] = defs
	}
	return json.MarshalIndent(config, "", "  ")
}

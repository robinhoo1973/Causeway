package core

import "testing"

func TestDNSServerOmitsDirectDetour(t *testing.T) {
	obj := dnsServerObject(DNSUpstream{
		Tag: "bootstrap", Type: "udp", Address: "223.5.5.5", Detour: "direct", Enabled: true,
	}, true)
	if _, ok := obj["detour"]; ok {
		t.Fatalf("direct detour must be omitted: %#v", obj)
	}
	obj = dnsServerObject(DNSUpstream{
		Tag: "remote", Type: "https", Address: "https://1.1.1.1/dns-query", Detour: "trojan-server", Enabled: true,
	}, true)
	if got := obj["detour"]; got != "trojan-server" {
		t.Fatalf("proxy detour not preserved: %#v", obj)
	}
}

func TestRouteRulesHijackExplicitTUNDNS(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DNS.Enabled = true
	cfg.DNS.DNSAddress = "172.19.0.2"
	rules := buildRouteRules(&cfg, DefaultBridgeConfig().Policies[NetworkHome], nil, "trojan-server")
	if len(rules) == 0 {
		t.Fatal("no route rules")
	}
	first, ok := rules[0].(map[string]any)
	if !ok || first["action"] != "hijack-dns" {
		t.Fatalf("first rule is not hijack-dns: %#v", rules[0])
	}
	cidrs, ok := first["ip_cidr"].([]string)
	if !ok || len(cidrs) != 1 || cidrs[0] != "172.19.0.2/32" {
		t.Fatalf("hijack CIDR = %#v", first["ip_cidr"])
	}
}

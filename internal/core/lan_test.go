package core

import "testing"

func TestDefaultLANGatewayConfig(t *testing.T) {
	dns := DefaultDNSConfig()
	cfg := DefaultLANGatewayConfig(dns)
	if cfg.Enabled || cfg.NAT != "external" || cfg.FailMode != "open" {
		t.Fatalf("unexpected defaults: %#v", cfg)
	}
	if cfg.DNS.Endpoint != "172.19.0.2" || cfg.DNS.Port != 53 {
		t.Fatalf("unexpected dns endpoint: %#v", cfg.DNS)
	}
}

func TestNormalizeLANGateway(t *testing.T) {
	cfg := Config{}
	cfg.Normalize()
	if len(cfg.LANGateway.Interfaces) == 0 || len(cfg.LANGateway.CIDRs) == 0 {
		t.Fatalf("lan gateway defaults not normalized: %#v", cfg.LANGateway)
	}
}

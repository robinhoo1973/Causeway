package langateway

import (
	"testing"

	"github.com/robinhoo1973/causeway/internal/core"
)

func TestValidateEnabledRequiresTUN(t *testing.T) {
	cfg := core.DefaultLANGatewayConfig(core.DefaultDNSConfig())
	cfg.Enabled = true
	dns := core.DefaultDNSConfig()
	dns.Enabled = false
	if err := Validate(cfg, dns); err == nil {
		t.Fatal("expected disabled DNS to be rejected")
	}
	if err := Validate(cfg, core.DefaultDNSConfig()); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejectsBadCIDRAndNAT(t *testing.T) {
	cfg := core.DefaultLANGatewayConfig(core.DefaultDNSConfig())
	cfg.Enabled = true
	cfg.CIDRs = []string{"not-a-cidr"}
	if err := Validate(cfg, core.DefaultDNSConfig()); err == nil {
		t.Fatal("expected invalid cidr to be rejected")
	}
	cfg = core.DefaultLANGatewayConfig(core.DefaultDNSConfig())
	cfg.Enabled = true
	cfg.NAT = "bogus"
	if err := Validate(cfg, core.DefaultDNSConfig()); err == nil {
		t.Fatal("expected invalid nat to be rejected")
	}
}

func TestDNSEndpoint(t *testing.T) {
	cfg := core.DefaultLANGatewayConfig(core.DefaultDNSConfig())
	if got := DNSEndpoint(cfg); got != "172.19.0.2:53" {
		t.Fatalf("unexpected endpoint: %s", got)
	}
}

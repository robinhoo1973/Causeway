//go:build !linux

package langateway

import (
	"fmt"
	"time"

	"github.com/robinhoo1973/causeway/internal/core"
)

func Apply(cfg core.LANGatewayConfig, dns core.DNSConfig) (Status, error) {
	status := Status{
		Enabled: cfg.Enabled, Interfaces: cfg.Interfaces, CIDRs: cfg.CIDRs,
		BypassCIDRs: cfg.BypassCIDRs, DNSEndpoint: DNSEndpoint(cfg),
		NAT: cfg.NAT, FailMode: cfg.FailMode, AllowProxyPort: cfg.AllowProxyPort,
		AvailableInterfaces: Interfaces(),
	}
	if cfg.Enabled {
		err := fmt.Errorf("LAN 网关当前仅支持 Linux")
		status.LastError = err.Error()
		return status, err
	}
	return status, nil
}

func Cleanup(cfg core.LANGatewayConfig) error { return nil }

func Inspect(cfg core.LANGatewayConfig, dns core.DNSConfig) Status {
	status := Status{
		Enabled: cfg.Enabled, Interfaces: cfg.Interfaces, CIDRs: cfg.CIDRs,
		BypassCIDRs: cfg.BypassCIDRs, DNSEndpoint: DNSEndpoint(cfg),
		NAT: cfg.NAT, FailMode: cfg.FailMode, AllowProxyPort: cfg.AllowProxyPort,
		AvailableInterfaces: Interfaces(),
	}
	if cfg.Enabled {
		status.LastError = "LAN 网关当前仅支持 Linux"
	}
	return status
}

func defaultRouteDevices() map[string]bool { return map[string]bool{} }

func WaitForTUN(timeout time.Duration) string { return "" }

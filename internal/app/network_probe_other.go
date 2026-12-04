//go:build !linux

package app

import "github.com/robinhoo1973/causeway/internal/core"

// newProbeEnv uses the system dialer and resolver; binding probes to the
// outgoing interface is implemented on Linux only.
func (s *Service) newProbeEnv(*core.Config) probeEnv {
	iface, gateway := defaultRoute()
	return probeEnv{iface: iface, gateway: gateway}
}

//go:build linux

package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/robinhoo1973/causeway/internal/core"
)

func defaultRoute() (string, string) {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return "", ""
	}
	return parseDefaultRoute(data)
}

// parseDefaultRoute returns the interface and gateway of the usable IPv4
// default route with the lowest metric in /proc/net/route.
func parseDefaultRoute(data []byte) (string, string) {
	const rtfUp = 0x1
	iface, gateway, best := "", "", int64(-1)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Scan()
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 8 || fields[1] != "00000000" || fields[7] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(fields[3], 16, 32)
		if err != nil || flags&rtfUp == 0 {
			continue
		}
		metric, err := strconv.ParseInt(fields[6], 10, 64)
		if err != nil {
			continue
		}
		if best < 0 || metric < best {
			iface, gateway, best = fields[0], parseHexIPv4(fields[2]), metric
		}
	}
	return iface, gateway
}

func interfaceMAC(iface string) string {
	if iface == "" || strings.ContainsAny(iface, "/\x00") {
		return ""
	}
	if data, err := os.ReadFile(filepath.Join("/sys/class/net", iface, "address")); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

func parseHexIPv4(value string) string {
	if len(value) != 8 {
		return ""
	}
	var octets [4]int
	for i := 0; i < 4; i++ {
		var octet int
		_, err := fmt.Sscanf(value[i*2:i*2+2], "%02x", &octet)
		if err != nil {
			return ""
		}
		octets[3-i] = octet
	}
	return fmt.Sprintf("%d.%d.%d.%d", octets[0], octets[1], octets[2], octets[3])
}

// newProbeEnv binds probes to the default-route interface (SO_BINDTODEVICE)
// and resolves names with that link's DNS servers, so neither the probes nor
// their DNS queries go through Causeway's TUN.
func (s *Service) newProbeEnv(cfg *core.Config) probeEnv {
	iface, gateway := defaultRoute()
	if iface == "" {
		return probeEnv{problem: "没有默认路由，网络可能已断开"}
	}
	control := bindToDevice(iface)
	env := probeEnv{iface: iface, gateway: gateway}
	env.dialer.Control = control
	if servers := filterDNSServers(s.linkDNSCandidates(gateway), iface, cfg.DNS); len(servers) > 0 {
		env.dialer.Resolver = boundResolver(control, servers)
	} else {
		env.dialer.Resolver = failingResolver()
	}
	return env
}

func bindToDevice(iface string) func(string, string, syscall.RawConn) error {
	return func(_, _ string, conn syscall.RawConn) error {
		var bindErr error
		if err := conn.Control(func(fd uintptr) { bindErr = unix.BindToDevice(int(fd), iface) }); err != nil {
			return err
		}
		if errors.Is(bindErr, unix.EPERM) {
			// Kernels before 5.7 need CAP_NET_RAW; probe unbound then.
			return nil
		}
		return bindErr
	}
}

// boundResolver is a pure-Go resolver that sends every query to the given
// servers over sockets bound like the probes.
func boundResolver(control func(string, string, syscall.RawConn) error, servers []string) *net.Resolver {
	var next atomic.Uint32
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		server := servers[int(next.Add(1)-1)%len(servers)]
		dialer := net.Dialer{Control: control}
		return dialer.DialContext(ctx, network, server)
	}}
}

// linkDNSCandidates lists DNS servers that may belong to the outgoing link,
// most specific first: systemd-resolved's upstream list, the resolv.conf
// saved before Causeway took over DNS, the current resolv.conf and finally
// the gateway (most home routers answer DNS).
func (s *Service) linkDNSCandidates(gateway string) []string {
	var candidates []string
	if data, err := os.ReadFile("/run/systemd/resolve/resolv.conf"); err == nil {
		candidates = append(candidates, resolvConfNameservers(data)...)
	}
	if backup, err := s.readDNSBackup(); err == nil && backup.Path == resolvConf {
		candidates = append(candidates, resolvConfNameservers(backup.Content)...)
	}
	if data, err := os.ReadFile(resolvConf); err == nil {
		candidates = append(candidates, resolvConfNameservers(data)...)
	}
	if gateway != "" {
		candidates = append(candidates, gateway)
	}
	return candidates
}

func resolvConfNameservers(data []byte) []string {
	var servers []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" {
			servers = append(servers, fields[1])
		}
	}
	return servers
}

// filterDNSServers keeps up to four usable servers as host:port. Loopback
// stubs and Causeway's own TUN DNS are dropped: they would answer from the
// data plane, not from the link being probed.
func filterDNSServers(candidates []string, iface string, dns core.DNSConfig) []string {
	var excluded []netip.Prefix
	if prefix, err := netip.ParsePrefix(dns.TUNAddress); err == nil {
		excluded = append(excluded, prefix.Masked())
	}
	if addr, err := netip.ParseAddr(dns.DNSAddress); err == nil {
		excluded = append(excluded, netip.PrefixFrom(addr, addr.BitLen()))
	}
	seen := map[netip.Addr]bool{}
	var out []string
	for _, candidate := range candidates {
		addr, err := netip.ParseAddr(candidate)
		if err != nil {
			continue
		}
		addr = addr.Unmap()
		if addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() {
			continue
		}
		if addr.Is6() && addr.IsLinkLocalUnicast() {
			if addr.Zone() == "" {
				addr = addr.WithZone(iface)
			} else if addr.Zone() != iface {
				continue
			}
		}
		blocked := false
		for _, prefix := range excluded {
			if prefix.Contains(addr.WithZone("")) {
				blocked = true
				break
			}
		}
		if blocked || seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, net.JoinHostPort(addr.String(), "53"))
		if len(out) == 4 {
			break
		}
	}
	return out
}

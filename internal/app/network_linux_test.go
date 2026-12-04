//go:build linux

package app

import (
	"slices"
	"testing"

	"github.com/robinhoo1973/causeway/internal/core"
)

func TestParseDefaultRoutePrefersLowestMetric(t *testing.T) {
	table := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
wlan0	00000000	0101A8C0	0003	0	0	600	00000000	0	0	0
eth0	00000000	0100000A	0003	0	0	100	00000000	0	0	0
down0	00000000	01010101	0002	0	0	1	00000000	0	0	0
eth0	0000000A	00000000	0001	0	0	100	00FFFFFF	0	0	0
`
	iface, gateway := parseDefaultRoute([]byte(table))
	if iface != "eth0" || gateway != "10.0.0.1" {
		t.Fatalf("default route = %s via %s", iface, gateway)
	}
}

func TestFilterDNSServersDropsLocalAndTUN(t *testing.T) {
	dns := core.DefaultDNSConfig()
	candidates := []string{
		"127.0.0.53", "::1", dns.DNSAddress, "172.19.0.1", "0.0.0.0",
		"192.168.1.1", "fe80::1", "fe80::2%eth9", "192.168.1.1", "2001:db8::53",
		"bogus", "10.0.0.1", "10.0.0.2",
	}
	got := filterDNSServers(candidates, "wlan0", dns)
	want := []string{"192.168.1.1:53", "[fe80::1%wlan0]:53", "[2001:db8::53]:53", "10.0.0.1:53"}
	if !slices.Equal(got, want) {
		t.Fatalf("servers = %v, want %v", got, want)
	}
}

func TestResolvConfNameservers(t *testing.T) {
	data := []byte("# generated\nnameserver 10.0.0.1\nsearch lan\nnameserver  fe80::1%eth0\nnameserver\n")
	if got := resolvConfNameservers(data); !slices.Equal(got, []string{"10.0.0.1", "fe80::1%eth0"}) {
		t.Fatalf("nameservers = %v", got)
	}
}

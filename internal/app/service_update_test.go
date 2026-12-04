package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/robinhoo1973/causeway/internal/core"
)

func readConfigFile(t *testing.T, svc *Service) []byte {
	t.Helper()
	data, err := os.ReadFile(svc.Store.Paths.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTwoServicesDoNotLoseEachOthersUpdates(t *testing.T) {
	first := newNodeService(t)
	second := New() // same env dirs, separate in-memory snapshot

	const perService = 15
	var wg sync.WaitGroup
	errs := make(chan error, 2*perService)
	for index, svc := range []*Service{first, second} {
		wg.Add(1)
		go func(index int, svc *Service) {
			defer wg.Done()
			for n := 0; n < perService; n++ {
				_, err := svc.ImportNodes([]core.Node{{
					Name: fmt.Sprintf("s%d-%d", index, n), Protocol: "trojan",
					Server: fmt.Sprintf("n%d-%d.example.net", index, n), Port: 443, Password: "p",
				}})
				errs <- err
			}
		}(index, svc)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := len(New().Nodes()); got != 2*perService {
		t.Fatalf("nodes after concurrent imports = %d, want %d", got, 2*perService)
	}

	// A stale snapshot must not overwrite another section on save.
	if err := first.SaveSplit(core.SplitConfig{Mode: core.ModeSmart, Adblock: false}); err != nil {
		t.Fatal(err)
	}
	if err := second.SaveUpstream(core.Upstream{Mode: "auto", Type: "http", Host: "proxy.example.net", Port: 3128}); err != nil {
		t.Fatal(err)
	}
	cfg := New().Config()
	if cfg.Split.Adblock || cfg.Upstream.Host != "proxy.example.net" {
		t.Fatalf("lost update: adblock=%v upstream=%q", cfg.Split.Adblock, cfg.Upstream.Host)
	}
}

func TestCorruptConfigIsNeverOverwritten(t *testing.T) {
	svc := newNodeService(t)
	if _, err := svc.ImportNode("trojan://secret@node.example.net:443#keep"); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{\"node\": {broken")
	if err := os.WriteFile(svc.Store.Paths.ConfigFile(), corrupt, 0o600); err != nil {
		t.Fatal(err)
	}

	status := svc.Status()
	if status.LastError == "" {
		t.Fatal("corrupt config not reported in status")
	}
	if status.Node.Name != "keep" {
		t.Fatalf("last good snapshot not kept: %#v", status.Node)
	}
	if err := svc.SaveSplit(core.DefaultSplitConfig()); err == nil {
		t.Fatal("save over a corrupt config succeeded")
	}
	if _, err := svc.DeployRuntime(); err == nil {
		t.Fatal("runtime deployed from a corrupt config without a last good one")
	}
	if result, err := svc.Apply(); err == nil || result.OK {
		t.Fatalf("apply from a corrupt config: %#v %v", result, err)
	}
	if !bytes.Equal(readConfigFile(t, svc), corrupt) {
		t.Fatal("corrupt config file was modified")
	}
	if _, err := os.Stat(svc.Store.Paths.Runtime("config.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("runtime written from a corrupt config: %v", err)
	}
}

func TestInvalidSavesLeaveConfigUnchanged(t *testing.T) {
	svc := newNodeService(t)
	if err := svc.SaveSplit(core.DefaultSplitConfig()); err != nil {
		t.Fatal(err)
	}
	before := readConfigFile(t, svc)
	cases := map[string]error{
		"upstream port": svc.SaveUpstream(core.Upstream{Mode: "auto", Type: "http", Host: "proxy.example.net", Port: 70000}),
		"upstream host": svc.SaveUpstream(core.Upstream{Mode: "auto", Type: "http", Host: "proxy example", Port: 80}),
		"dns address": svc.SaveDNS(func() core.DNSConfig {
			dns := core.DefaultDNSConfig()
			dns.DNSAddress = "172.19.0.2; rm -rf /"
			return dns
		}()),
		"split mode":      svc.SaveSplit(core.SplitConfig{Mode: "everything"}),
		"source category": svc.SaveSources(core.SourceConfig{Sources: []core.Source{{Category: "../../etc/x", Name: "x", URL: "https://example.net/x", Enabled: true}}}),
		"source url":      svc.SaveSources(core.SourceConfig{Sources: []core.Source{{Category: core.SourceChnlist, Name: "x", URL: "http://example.net/x", Enabled: true}}}),
		"node port": func() error {
			_, err := svc.SaveNode(core.Node{Name: "x", Server: "x.example.net", Port: 0, Password: "p"})
			return err
		}(),
	}
	for name, err := range cases {
		if err == nil {
			t.Errorf("%s: invalid value accepted", name)
		}
	}
	if !bytes.Equal(readConfigFile(t, svc), before) {
		t.Fatal("config changed after rejected saves")
	}
}

func TestSaveNodeNeverMovesSecretsToAnotherEndpoint(t *testing.T) {
	svc := newNodeService(t)
	if _, err := svc.SaveNode(core.Node{Name: "n1", Protocol: "trojan", Server: "a.example.net", Port: 443, Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	view, err := svc.SaveNode(core.Node{Name: "n1", Server: "A.example.net", Port: 8443, Password: core.MaskedSecret})
	if err != nil {
		t.Fatalf("masked password on same endpoint: %v", err)
	}
	if view.Password != core.MaskedSecret || svc.Config().Node.Password != "secret" || svc.Config().Node.Port != 8443 {
		t.Fatalf("masked password not kept: view=%#v", view)
	}
	before := readConfigFile(t, svc)
	if _, err := svc.SaveNode(core.Node{Name: "n1", Server: "evil.example.net", Port: 443, Password: core.MaskedSecret}); !errors.Is(err, errCredentialsRequired) {
		t.Fatalf("server change reused stored password: %v", err)
	}
	if _, err := svc.SaveNode(core.Node{Name: "n1", Protocol: "shadowsocks", Server: "a.example.net", Port: 443, Method: "aes-256-gcm"}); !errors.Is(err, errCredentialsRequired) {
		t.Fatalf("protocol change reused stored password: %v", err)
	}
	if _, err := svc.SaveNode(core.Node{Name: "n2", Server: "a.example.net", Port: 443}); err == nil {
		t.Fatal("new name saved without credentials")
	}
	if !bytes.Equal(readConfigFile(t, svc), before) {
		t.Fatal("rejected node saves changed config")
	}

	if _, err := svc.SaveNode(core.Node{Name: "anon", Protocol: "socks", Server: "s.example.net", Port: 1080}); err != nil {
		t.Fatalf("anonymous socks node: %v", err)
	}
	if svc.Config().Node.Password != "" {
		t.Fatal("anonymous socks node got a password")
	}

	hy, err := svc.SaveNode(core.Node{Name: "hy", Protocol: "hysteria2", Server: "h.example.net", Port: 443, Password: "p", Obfs: "salamander", ObfsPassword: "op"})
	if err != nil {
		t.Fatal(err)
	}
	if hy.ObfsPassword != core.MaskedSecret {
		t.Fatalf("obfs password not masked: %q", hy.ObfsPassword)
	}
	if _, err := svc.SaveNode(hy.Node()); err != nil {
		t.Fatalf("round trip of masked view: %v", err)
	}
	node := svc.Config().Node
	if node.Password != "p" || node.ObfsPassword != "op" || node.Obfs != "salamander" {
		t.Fatalf("round trip lost secrets: %#v", node)
	}
}

func TestImportNodesIsAtomicAndRefreshesActiveNode(t *testing.T) {
	svc := newNodeService(t)
	added, err := svc.ImportNodes([]core.Node{
		{Name: "ok", Protocol: "trojan", Server: "ok.example.net", Port: 443, Password: "p"},
		{Name: "bad", Protocol: "trojan", Server: "bad.example.net", Port: 0, Password: "p"},
	})
	if err == nil || added != 0 || len(svc.Nodes()) != 0 {
		t.Fatalf("partial import: added=%d err=%v nodes=%d", added, err, len(svc.Nodes()))
	}
	if _, err := svc.ImportNodes([]core.Node{{Name: "a", Protocol: "trojan", Server: "a.example.net", Port: 443, Password: "old"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateNode("a"); err != nil {
		t.Fatal(err)
	}
	added, err = svc.ImportNodes([]core.Node{{Name: "a", Protocol: "trojan", Server: "a.example.net", Port: 443, Password: "new"}})
	if err != nil || added != 0 {
		t.Fatalf("re-import: added=%d err=%v", added, err)
	}
	if got := svc.Config().Node.Password; got != "new" {
		t.Fatalf("active node not refreshed by re-import: %q", got)
	}
}

func TestUpstreamPasswordIsMaskedAndRoundTrips(t *testing.T) {
	svc := newNodeService(t)
	if err := svc.SaveUpstream(core.Upstream{Mode: "auto", Type: "socks5", Host: "proxy.example.net", Port: 1080, Username: "u", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	status := svc.Status()
	if status.Upstream.Password != core.MaskedSecret {
		t.Fatalf("upstream password exposed in status: %q", status.Upstream.Password)
	}
	if data, _ := json.Marshal(status); strings.Contains(string(data), "\"pw\"") {
		t.Fatal("upstream password present in status JSON")
	}
	if err := svc.SaveUpstream(status.Upstream); err != nil {
		t.Fatal(err)
	}
	if got := svc.Config().Upstream.Password; got != "pw" {
		t.Fatalf("masked password not kept: %q", got)
	}
	up := status.Upstream
	up.Password = ""
	if err := svc.SaveUpstream(up); err != nil {
		t.Fatal(err)
	}
	if got := svc.Config().Upstream.Password; got != "" {
		t.Fatalf("empty password did not clear: %q", got)
	}
}

func TestTrustNetworkUsesDetectedFingerprint(t *testing.T) {
	svc := newNodeService(t)
	if err := svc.TrustNetwork(core.NetworkHome); err == nil {
		t.Fatal("trusted a network without a detected fingerprint")
	}
	state, _ := json.Marshal(NetworkState{Mode: core.NetworkHome, Fingerprint: "fp-1"})
	if err := os.MkdirAll(svc.Store.Paths.StateDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svc.Store.Paths.State("network.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := svc.TrustNetwork(core.NetworkHome); err != nil {
			t.Fatal(err)
		}
	}
	trusted := svc.Config().Bridge.Trusted[core.NetworkHome]
	if len(trusted) != 1 || trusted[0] != "fp-1" {
		t.Fatalf("trusted = %v", trusted)
	}
	if err := svc.PinNetwork(core.NetworkOffice); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.readNetworkState(); got.Fingerprint != "fp-1" || got.Mode != core.NetworkOffice || !got.Pinned {
		t.Fatalf("pinned mode lost fingerprint: %#v", got)
	}
}

func TestUpstreamProxyURLKeepsTypeAndCredentials(t *testing.T) {
	proxy := upstreamProxyURL(core.Upstream{Type: "socks5", Host: "proxy.example.net", Port: 1080, Username: "u", Password: "p@ss"})
	if proxy == nil || proxy.Scheme != "socks5" || proxy.Host != "proxy.example.net:1080" {
		t.Fatalf("proxy = %v", proxy)
	}
	if password, _ := proxy.User.Password(); proxy.User.Username() != "u" || password != "p@ss" {
		t.Fatalf("credentials = %v", proxy.User)
	}
	if proxy := upstreamProxyURL(core.Upstream{Type: "http", Host: "::1", Port: 8080}); proxy.String() != "http://[::1]:8080" {
		t.Fatalf("ipv6 proxy = %v", proxy)
	}
}

func TestMergeSourceResultsKeepsConcurrentEdits(t *testing.T) {
	current := core.SourceConfig{Sources: []core.Source{
		{Category: core.SourceChnlist, Name: "same", URL: "https://a.example.net", Enabled: true},
		{Category: core.SourceChnlist, Name: "edited", URL: "https://new.example.net", Enabled: true},
	}}
	results := core.SourceConfig{Sources: []core.Source{
		{Category: core.SourceChnlist, Name: "same", URL: "https://a.example.net", Enabled: true, Status: "ready", Count: 3},
		{Category: core.SourceChnlist, Name: "edited", URL: "https://old.example.net", Enabled: true, Status: "ready", Count: 9},
		{Category: core.SourceChnlist, Name: "removed", URL: "https://gone.example.net", Enabled: true, Status: "ready"},
	}}
	mergeSourceResults(&current, results)
	if current.Sources[0].Status != "ready" || current.Sources[0].Count != 3 {
		t.Fatalf("result not merged: %#v", current.Sources[0])
	}
	if current.Sources[1].Status != "" || current.Sources[1].URL != "https://new.example.net" {
		t.Fatalf("stale result overwrote edit: %#v", current.Sources[1])
	}
	if len(current.Sources) != 2 {
		t.Fatalf("removed source came back: %#v", current.Sources)
	}
}

func TestParseWindowsDNSBackup(t *testing.T) {
	entries, err := parseWindowsDNSBackup([]byte(`{"InterfaceAlias":"Wi-Fi","ServerAddresses":["192.168.1.1","fe80::1"]}`))
	if err != nil || len(entries) != 1 || len(entries[0].ServerAddresses) != 2 {
		t.Fatalf("single object: %#v %v", entries, err)
	}
	entries, err = parseWindowsDNSBackup([]byte(`[{"InterfaceAlias":"Ethernet","ServerAddresses":[]},{"InterfaceAlias":"O\u2019Brien","ServerAddresses":null}]`))
	if err != nil || len(entries) != 2 {
		t.Fatalf("array: %#v %v", entries, err)
	}
	for _, bad := range []string{
		`[{"InterfaceAlias":"Wi-Fi","ServerAddresses":["1.1.1.1'; Remove-Item C:\\ -Recurse; '"]}]`,
		`[{"InterfaceAlias":"Wi-Fi\n; calc","ServerAddresses":[]}]`,
		`[{"InterfaceAlias":"","ServerAddresses":[]}]`,
		`"not json object"`,
	} {
		if _, err := parseWindowsDNSBackup([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestRuntimeHasDNSHijack(t *testing.T) {
	if !runtimeHasDNSHijack([]byte(`{"inbounds":[{"type":"mixed"},{"type":"tun","dns_mode":"hijack"}]}`)) {
		t.Fatal("hijack TUN not detected")
	}
	if runtimeHasDNSHijack([]byte(`{"inbounds":[{"type":"mixed","tag":"\"type\": \"tun\""}]}`)) {
		t.Fatal("string match fooled the check")
	}
}

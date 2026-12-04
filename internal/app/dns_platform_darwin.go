//go:build darwin

package app

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

func networksetup(args ...string) (string, error) {
	out, err := exec.Command("networksetup", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func platformDNSBackup() (dnsBackup, error) {
	servicesOut, err := networksetup("-listallnetworkservices")
	if err != nil {
		return dnsBackup{}, fmt.Errorf("networksetup: %w", err)
	}
	values := map[string][]string{}
	for _, line := range strings.Split(servicesOut, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "An asterisk") || strings.HasPrefix(line, "*") {
			continue
		}
		out, err := networksetup("-getdnsservers", line)
		if err != nil {
			continue
		}
		var servers []string
		if !strings.Contains(out, "There aren't any DNS Servers") {
			for _, server := range strings.Split(out, "\n") {
				if server = strings.TrimSpace(server); server != "" {
					servers = append(servers, server)
				}
			}
		}
		values[line] = servers
	}
	if len(values) == 0 {
		return dnsBackup{}, fmt.Errorf("没有可备份的网络服务")
	}
	data, err := json.Marshal(values)
	if err != nil {
		return dnsBackup{}, err
	}
	return dnsBackup{Kind: "darwin-networksetup", Content: data}, nil
}

func platformApplyDNS(address string) (dnsMethod, error) {
	return dnsMethod{}, fmt.Errorf("DNS 系统接管当前仅支持 Linux")
}

// platformDNSRouted cannot be verified here: the system resolver is not
// changed, and only queries that enter the TUN are hijacked.
func platformDNSRouted(address string) (string, string) {
	return LeakUnverified, "macOS 不修改系统 DNS，仅依赖 TUN 劫持进入隧道的 53 端口查询；当前 DNS " + platformNameserver()
}

func platformDNSRestore(backup dnsBackup) error {
	var values map[string][]string
	if err := json.Unmarshal(backup.Content, &values); err != nil {
		return err
	}
	var firstErr error
	for service, servers := range values {
		if len(servers) == 0 {
			if _, err := networksetup("-setdnsservers", service, "Empty"); err != nil && firstErr == nil {
				firstErr = err
			}
			continue
		}
		args := append([]string{"-setdnsservers", service}, servers...)
		if _, err := networksetup(args...); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func platformFlushDNS() {
	_ = exec.Command("dscacheutil", "-flushcache").Run()
	_ = exec.Command("killall", "-HUP", "mDNSResponder").Run()
}

func platformNameserver() string {
	out, err := exec.Command("scutil", "--dns").Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "nameserver[") {
				if _, value, ok := strings.Cut(line, ":"); ok {
					if value = strings.TrimSpace(value); value != "" {
						return value
					}
				}
			}
		}
	}
	return ""
}

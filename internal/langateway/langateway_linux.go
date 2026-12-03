//go:build linux

package langateway

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/robinhoo1973/causeway/internal/core"
)

var tunRoute = regexp.MustCompile(`default\s+dev\s+(\S+)`)
var causewayTUN = regexp.MustCompile(`^(tun[0-9]+|causeway[0-9]*)$`)

func command(name string, args ...string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		for _, candidate := range []string{"/usr/sbin/" + name, "/sbin/" + name, "/usr/bin/" + name} {
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				path = candidate
				break
			}
		}
	}
	if path == "" {
		return "", fmt.Errorf("找不到命令: %s", name)
	}
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), "PATH=/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		return output.String(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(output.String()))
	}
	return output.String(), nil
}

func commandInput(input, name string, args ...string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		for _, candidate := range []string{"/usr/sbin/" + name, "/sbin/" + name, "/usr/bin/" + name} {
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				path = candidate
				break
			}
		}
	}
	if path == "" {
		return "", fmt.Errorf("找不到命令: %s", name)
	}
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), "PATH=/usr/local/sbin:/usr/sbin:/usr/bin:/sbin:/bin")
	cmd.Stdin = strings.NewReader(input)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Run(); err != nil {
		return output.String(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(output.String()))
	}
	return output.String(), nil
}

func ignore(name string, args ...string) {
	_, _ = command(name, args...)
}

func FindTUN() string {
	if out, err := command("ip", "route", "show", "table", "2022"); err == nil {
		if match := tunRoute.FindStringSubmatch(out); len(match) == 2 {
			return match[1]
		}
	}
	if out, err := command("ip", "-o", "link", "show", "type", "tun"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				name := strings.TrimSuffix(fields[1], ":")
				if causewayTUN.MatchString(name) {
					return name
				}
			}
		}
	}
	return ""
}

func defaultRouteDevices() map[string]bool {
	devices := map[string]bool{}
	out, err := command("ip", "route", "show", "default")
	if err != nil {
		return devices
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "dev" {
				devices[fields[i+1]] = true
			}
		}
	}
	return devices
}

func interfaceExists(name string) bool {
	_, err := command("ip", "link", "show", "dev", name)
	return err == nil
}

func ipForward() bool {
	data, err := os.ReadFile("/proc/sys/net/ipv4/ip_forward")
	return err == nil && strings.TrimSpace(string(data)) == "1"
}

func enableIPForward() error {
	if ipForward() {
		return nil
	}
	return os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1\n"), 0o644)
}

func Apply(cfg core.LANGatewayConfig, dns core.DNSConfig) (Status, error) {
	if err := Validate(cfg, dns); err != nil {
		return Status{Enabled: cfg.Enabled, LastError: err.Error()}, err
	}
	status := Status{
		Enabled: cfg.Enabled, Interfaces: cfg.Interfaces, CIDRs: cfg.CIDRs,
		BypassCIDRs: cfg.BypassCIDRs, DNSEndpoint: DNSEndpoint(cfg),
		NAT: cfg.NAT, FailMode: cfg.FailMode, AllowProxyPort: cfg.AllowProxyPort,
		AvailableInterfaces: Interfaces(), TUN: FindTUN(),
	}
	if !cfg.Enabled {
		return status, nil
	}
	eligible := map[string]bool{}
	for _, name := range Interfaces() {
		eligible[name] = true
	}
	for _, name := range cfg.Interfaces {
		if !interfaceExists(name) {
			err := fmt.Errorf("LAN 接口不存在: %s", name)
			status.LastError = err.Error()
			return status, err
		}
		if !eligible[name] {
			err := fmt.Errorf("接口 %s 不适合作为 LAN 网关（需要 IPv4 且不是默认路由/TUN/VPN）", name)
			status.LastError = err.Error()
			return status, err
		}
	}
	if status.TUN == "" {
		err := fmt.Errorf("未找到 Causeway TUN 接口，请先启动数据面")
		status.LastError = err.Error()
		return status, err
	}
	if err := enableIPForward(); err != nil {
		status.LastError = err.Error()
		return status, err
	}

	cleanupRules()
	script := fmt.Sprintf(`table inet %s {
  chain prerouting {
    type filter hook prerouting priority mangle; policy accept;
    iifname %s ip saddr %s ip daddr != %s meta mark set %d
  }
  chain forward {
    type filter hook forward priority 0; policy accept;
    meta mark %d accept
  }
}
`, CoreTable, setList(cfg.Interfaces), cidrList(cfg.CIDRs), cidrList(cfg.BypassCIDRs), Mark, Mark)
	if _, err := commandInput(script, "nft", "-f", "-"); err != nil {
		status.LastError = err.Error()
		return status, err
	}
	if cfg.NAT == "auto" {
		nat := fmt.Sprintf(`table ip %s {
  chain postrouting {
    type nat hook postrouting priority srcnat; policy accept;
    oifname "%s" ip saddr %s masquerade
  }
}
`, NATTable, status.TUN, cidrList(cfg.CIDRs))
		if _, err := commandInput(nat, "nft", "-f", "-"); err != nil {
			cleanupRules()
			status.LastError = err.Error()
			return status, err
		}
	}
	if _, err := command("ip", "rule", "add", "fwmark", "0x1", "lookup", "1001", "pref", "100"); err != nil {
		cleanupRules()
		status.LastError = err.Error()
		return status, err
	}
	if _, err := command("ip", "route", "add", "default", "dev", status.TUN, "table", "1001"); err != nil {
		cleanupRules()
		status.LastError = err.Error()
		return status, err
	}
	status.IPForward = ipForward()
	status.RulesInstalled = true
	status.Healthy = true
	return status, nil
}

func cleanupRules() {
	ignore("nft", "delete", "table", "inet", CoreTable)
	ignore("nft", "delete", "table", "ip", NATTable)
	ignore("nft", "delete", "table", "inet", GuardTable)
	ignore("ip", "rule", "del", "fwmark", "0x1", "lookup", "1001", "pref", "100")
	ignore("ip", "route", "flush", "table", "1001")
}

func Cleanup(cfg core.LANGatewayConfig) error {
	cleanupRules()
	if cfg.Enabled && cfg.FailMode == "closed" {
		script := fmt.Sprintf(`table inet %s {
  chain forward {
    type filter hook forward priority 0; policy accept;
    iifname %s drop
  }
}
`, GuardTable, setList(cfg.Interfaces))
		if _, err := commandInput(script, "nft", "-f", "-"); err != nil {
			return err
		}
	}
	return nil
}

func Inspect(cfg core.LANGatewayConfig, dns core.DNSConfig) Status {
	status := Status{
		Enabled: cfg.Enabled, Interfaces: cfg.Interfaces, CIDRs: cfg.CIDRs,
		BypassCIDRs: cfg.BypassCIDRs, DNSEndpoint: DNSEndpoint(cfg),
		NAT: cfg.NAT, FailMode: cfg.FailMode, AllowProxyPort: cfg.AllowProxyPort,
		AvailableInterfaces: Interfaces(), TUN: FindTUN(),
	}
	status.IPForward = ipForward()
	if !cfg.Enabled {
		return status
	}
	_, nftErr := command("nft", "list", "table", "inet", CoreTable)
	ruleOut, _ := command("ip", "rule", "show")
	routeOut, _ := command("ip", "route", "show", "table", "1001")
	status.RulesInstalled = nftErr == nil &&
		strings.Contains(ruleOut, "fwmark 0x1 lookup 1001") &&
		strings.Contains(routeOut, "default dev "+status.TUN)
	if status.TUN == "" {
		status.LastError = "未找到 Causeway TUN 接口"
	} else if !status.RulesInstalled {
		status.LastError = "LAN 网关路由规则未安装"
	}
	status.Healthy = status.RulesInstalled && status.TUN != "" && status.DNSEndpoint != ""
	return status
}

func WaitForTUN(timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	for {
		if tun := FindTUN(); tun != "" {
			return tun
		}
		if time.Now().After(deadline) {
			return ""
		}
		time.Sleep(250 * time.Millisecond)
	}
}

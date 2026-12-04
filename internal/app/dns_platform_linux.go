//go:build linux

package app

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/langateway"
)

func platformDNSBackup() (dnsBackup, error) {
	path := resolvConf
	data, err := os.ReadFile(path)
	if err != nil {
		return dnsBackup{}, err
	}
	info, _ := os.Stat(path)
	mode := uint32(0o644)
	if info != nil {
		mode = uint32(info.Mode().Perm())
	}
	return dnsBackup{Kind: "file", Path: path, Content: data, Mode: mode}, nil
}

const resolvConf = "/etc/resolv.conf"

// resolvConfTarget returns the file that /etc/resolv.conf resolves to; the
// symlink itself is never replaced.
func resolvConfTarget() (string, error) {
	path := resolvConf
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return filepath.Clean(target), nil
}

func hasResolvectl() bool {
	_, err := exec.LookPath("resolvectl")
	return err == nil
}

func platformApplyDNS(address string) (dnsMethod, error) {
	if strings.TrimSpace(address) == "" {
		return dnsMethod{}, fmt.Errorf("DNS 地址为空")
	}
	tun := langateway.WaitForTUN(15 * time.Second)
	if tun == "" {
		return dnsMethod{}, fmt.Errorf("等待 TUN 接口超时，无法接管系统 DNS")
	}
	if hasResolvectl() {
		if err := runDNS("resolvectl", "dns", tun, address); err != nil {
			return dnsMethod{}, err
		}
		if err := runDNS("resolvectl", "domain", tun, "~."); err != nil {
			return dnsMethod{}, err
		}
		return dnsMethod{Method: "resolved"}, runDNS("resolvectl", "flush-caches")
	}
	target, err := resolvConfTarget()
	if err != nil {
		return dnsMethod{}, err
	}
	if err := config.AtomicWrite(target, []byte("nameserver "+address+"\n"), 0o644); err != nil {
		return dnsMethod{}, err
	}
	return dnsMethod{Method: "file", Target: target}, nil
}

// platformDNSRestore undoes exactly what platformApplyDNS did. A resolved
// takeover is reverted on the link and never rewrites resolv.conf (which is
// usually the systemd stub). A file takeover is restored only into the file
// that /etc/resolv.conf currently resolves to, and only if that is the file
// that was written.
func platformDNSRestore(backup dnsBackup) error {
	if backup.Path != resolvConf || len(backup.Content) == 0 {
		return fmt.Errorf("DNS 备份无效")
	}
	method := backup.Method
	if method == "" {
		// Backups written before 0.4.6 do not record the method; those
		// versions used resolvectl whenever it was installed.
		method = "file"
		if hasResolvectl() {
			method = "resolved"
		}
	}
	switch method {
	case "resolved":
		if !hasResolvectl() {
			return fmt.Errorf("接管时使用了 systemd-resolved，但当前找不到 resolvectl")
		}
		if tun := langateway.FindTUN(); tun != "" {
			_ = runDNS("resolvectl", "revert", tun)
		}
		return nil
	case "file":
		target, err := resolvConfTarget()
		if err != nil {
			return err
		}
		if backup.Target != "" && backup.Target != target {
			return fmt.Errorf("%s 现在指向 %s，与接管时写入的 %s 不同，已拒绝覆盖", resolvConf, target, backup.Target)
		}
		mode := os.FileMode(backup.Mode).Perm()
		if mode == 0 {
			mode = 0o644
		}
		return config.AtomicWrite(target, backup.Content, mode)
	default:
		return fmt.Errorf("未知的 DNS 接管方式: %q", backup.Method)
	}
}

func platformFlushDNS() {
	if _, err := exec.LookPath("resolvectl"); err == nil {
		_ = runDNS("resolvectl", "flush-caches")
	}
}

func platformNameserver() string {
	data, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" {
			return fields[1]
		}
	}
	return ""
}

// platformDNSRouted checks that the system resolver actually sends queries to
// the TUN DNS address, either through resolv.conf or a resolved link route.
func platformDNSRouted(address string) (string, string) {
	nameserver := platformNameserver()
	if nameserver == address {
		return LeakPass, "resolv.conf nameserver " + nameserver
	}
	if hasResolvectl() {
		tun := langateway.FindTUN()
		if tun == "" {
			return LeakFail, "未找到 TUN 接口"
		}
		dns, _ := exec.Command("resolvectl", "dns", tun).Output()
		domain, _ := exec.Command("resolvectl", "domain", tun).Output()
		if strings.Contains(string(dns), address) && strings.Contains(string(domain), "~.") {
			return LeakPass, "systemd-resolved: " + tun + " → " + address + "（~.）"
		}
		return LeakFail, fmt.Sprintf("systemd-resolved 未把全部域名路由到 %s；resolv.conf nameserver %s", address, nameserver)
	}
	return LeakFail, fmt.Sprintf("resolv.conf nameserver 为 %q，不是 %s", nameserver, address)
}

func runDNS(name string, args ...string) error {
	path, err := exec.LookPath(name)
	if err != nil {
		return err
	}
	cmd := exec.Command(path, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return nil
}

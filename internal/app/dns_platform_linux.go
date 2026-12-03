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

	"github.com/robinhoo1973/causeway/internal/langateway"
)

func platformDNSBackup() (dnsBackup, error) {
	path := "/etc/resolv.conf"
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

func platformApplyDNS(address string) error {
	if strings.TrimSpace(address) == "" {
		return fmt.Errorf("DNS 地址为空")
	}
	tun := langateway.WaitForTUN(15 * time.Second)
	if tun == "" {
		return fmt.Errorf("等待 TUN 接口超时，无法接管系统 DNS")
	}
	if _, err := exec.LookPath("resolvectl"); err == nil {
		if err := runDNS("resolvectl", "dns", tun, address); err != nil {
			return err
		}
		if err := runDNS("resolvectl", "domain", tun, "~."); err != nil {
			return err
		}
		return runDNS("resolvectl", "flush-caches")
	}
	path := "/etc/resolv.conf"
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	return os.WriteFile(path, []byte("nameserver "+address+"\n"), 0o644)
}

func platformDNSRestore(backup dnsBackup) error {
	if backup.Path == "" || len(backup.Content) == 0 {
		return fmt.Errorf("DNS 备份无效")
	}
	if _, err := exec.LookPath("resolvectl"); err == nil {
		if tun := langateway.FindTUN(); tun != "" {
			_ = runDNS("resolvectl", "revert", tun)
		}
		_ = runDNS("resolvectl", "flush-caches")
	}
	return os.WriteFile(backup.Path, backup.Content, os.FileMode(backup.Mode))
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

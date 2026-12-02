package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/platform"
)

type dnsBackup struct {
	Path      string    `json:"path"`
	Content   []byte    `json:"content"`
	Mode      uint32    `json:"mode"`
	CreatedAt time.Time `json:"created_at"`
}

type LeakCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type LeakResult struct {
	OK     bool        `json:"ok"`
	Checks []LeakCheck `json:"checks"`
}

func (s *Service) BackupDNS() (string, error) {
	path := "/etc/resolv.conf"
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	info, _ := os.Stat(path)
	mode := uint32(0o644)
	if info != nil {
		mode = uint32(info.Mode().Perm())
	}
	backup := dnsBackup{Path: path, Content: data, Mode: mode, CreatedAt: time.Now()}
	payload, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return "", err
	}
	target := s.Store.Paths.State("dns-backup.json")
	if err := config.AtomicWrite(target, append(payload, '\n'), 0o600); err != nil {
		return "", err
	}
	return target, nil
}

func (s *Service) RestoreDNS() (string, error) {
	path := s.Store.Paths.State("dns-backup.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("没有 DNS 备份: %w", err)
	}
	var backup dnsBackup
	if err := json.Unmarshal(data, &backup); err != nil {
		return "", err
	}
	if backup.Path == "" || len(backup.Content) == 0 {
		return "", fmt.Errorf("DNS 备份无效")
	}
	if err := os.WriteFile(backup.Path, backup.Content, os.FileMode(backup.Mode)); err != nil {
		return "", err
	}
	flushDNSCache()
	return fmt.Sprintf("已恢复 %s（备份时间 %s）", backup.Path, backup.CreatedAt.Format(time.RFC3339)), nil
}

func flushDNSCache() {
	if platform.HasCommand("resolvectl") {
		_ = platform.CommandVersion("resolvectl", "flush-caches")
	}
}

func (s *Service) DNSLeakTest() (LeakResult, error) {
	result := LeakResult{OK: true}
	add := func(name string, ok bool, detail string) {
		result.Checks = append(result.Checks, LeakCheck{Name: name, OK: ok, Detail: detail})
		if !ok {
			result.OK = false
		}
	}
	service := platform.SystemctlShow("causeway.service")
	add("causeway.service", service.OK, service.Active)
	runtime := s.Store.Paths.Runtime("config.json")
	data, err := os.ReadFile(runtime)
	if err != nil {
		add("运行配置", false, err.Error())
	} else {
		text := string(data)
		add("dns_mode=hijack", strings.Contains(text, `"dns_mode": "hijack"`), runtime)
		add("TUN inbound", strings.Contains(text, `"type": "tun"`), runtime)
	}
	cfg := s.Config()
	if cfg.DNS.Mode == "hijack" && cfg.DNS.Enabled {
		add("DNS 接管配置", true, cfg.DNS.TUNAddress+" → "+cfg.DNS.DNSAddress)
	} else {
		add("DNS 接管配置", false, "DNS 接管未启用")
	}
	nameserver := systemNameserver()
	add("系统 DNS", nameserver != "", nameserver)
	add("DoT 阻断", cfg.DNS.BlockDoT, fmt.Sprintf("%v", cfg.DNS.BlockDoT))
	add("失败关闭", cfg.DNS.FailClosed, fmt.Sprintf("%v", cfg.DNS.FailClosed))
	return result, nil
}

func systemNameserver() string {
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

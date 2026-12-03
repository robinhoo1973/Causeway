package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
)

type dnsBackup struct {
	Kind      string    `json:"kind,omitempty"`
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
	backup, err := platformDNSBackup()
	if err != nil {
		return "", err
	}
	backup.CreatedAt = time.Now()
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

// EnsureDNSBackup keeps the original system DNS settings for the next
// restore. Repeated Apply calls must not overwrite the original backup with
// the TUN nameserver.
func (s *Service) EnsureDNSBackup() (string, error) {
	path := s.Store.Paths.State("dns-backup.json")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	return s.BackupDNS()
}

// ApplyDNS points the system resolver at the Causeway TUN address.
func (s *Service) ApplyDNS() error {
	cfg := s.Config()
	if !cfg.DNS.Enabled || cfg.DNS.Mode != "hijack" {
		return nil
	}
	path, err := s.EnsureDNSBackup()
	if err != nil {
		return err
	}
	_ = path
	return platformApplyDNS(cfg.DNS.DNSAddress)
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
	if len(backup.Content) == 0 {
		return "", fmt.Errorf("DNS 备份无效")
	}
	if err := platformDNSRestore(backup); err != nil {
		return "", err
	}
	platformFlushDNS()
	label := backup.Path
	if label == "" {
		label = backup.Kind
	}
	return fmt.Sprintf("已恢复 %s（备份时间 %s）", label, backup.CreatedAt.Format(time.RFC3339)), nil
}

func (s *Service) DNSLeakTest() (LeakResult, error) {
	result := LeakResult{OK: true}
	add := func(name string, ok bool, detail string) {
		result.Checks = append(result.Checks, LeakCheck{Name: name, OK: ok, Detail: detail})
		if !ok {
			result.OK = false
		}
	}
	service := s.dataPlaneState()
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
	nameserver := platformNameserver()
	add("系统 DNS", nameserver != "", nameserver)
	add("DoT 阻断", cfg.DNS.BlockDoT, fmt.Sprintf("%v", cfg.DNS.BlockDoT))
	add("失败关闭", cfg.DNS.FailClosed, fmt.Sprintf("%v", cfg.DNS.FailClosed))
	return result, nil
}

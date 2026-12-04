package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
)

type dnsBackup struct {
	Kind    string `json:"kind,omitempty"`
	Path    string `json:"path"`
	Content []byte `json:"content"`
	Mode    uint32 `json:"mode"`
	// Method and Target record how ApplyDNS changed the system ("resolved"
	// per-link DNS, or "file" written to Target) so that restore undoes
	// exactly that change. Empty means a backup from before 0.4.6 or one
	// that was never applied.
	Method    string    `json:"method,omitempty"`
	Target    string    `json:"target,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// dnsMethod describes the system change made by platformApplyDNS.
type dnsMethod struct {
	Method string
	Target string
}

const (
	LeakPass       = "pass"
	LeakFail       = "fail"
	LeakUnverified = "unverified"
)

type LeakCheck struct {
	Name string `json:"name"`
	// OK is false only for a failed check; unverified checks stay OK so that
	// older clients do not report them as leaks.
	OK     bool   `json:"ok"`
	Status string `json:"status"` // pass | fail | unverified
	Detail string `json:"detail"`
}

type LeakResult struct {
	OK     bool        `json:"ok"`
	Checks []LeakCheck `json:"checks"`
}

func (s *Service) dnsBackupPath() string { return s.Store.Paths.State("dns-backup.json") }

func (s *Service) writeDNSBackup(backup dnsBackup) (string, error) {
	if err := s.Store.Paths.EnsureConfig(); err != nil {
		return "", err
	}
	payload, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return "", err
	}
	target := s.dnsBackupPath()
	if err := config.AtomicWrite(target, append(payload, '\n'), 0o600); err != nil {
		return "", err
	}
	return target, nil
}

func (s *Service) readDNSBackup() (dnsBackup, error) {
	var backup dnsBackup
	data, err := os.ReadFile(s.dnsBackupPath())
	if err != nil {
		return backup, fmt.Errorf("没有 DNS 备份: %w", err)
	}
	if err := json.Unmarshal(data, &backup); err != nil {
		return backup, fmt.Errorf("DNS 备份损坏: %w", err)
	}
	return backup, nil
}

func (s *Service) BackupDNS() (string, error) {
	backup, err := platformDNSBackup()
	if err != nil {
		return "", err
	}
	backup.CreatedAt = time.Now()
	return s.writeDNSBackup(backup)
}

// EnsureDNSBackup keeps the original system DNS settings for the next
// restore. Repeated Apply calls must not overwrite the original backup with
// the TUN nameserver.
func (s *Service) EnsureDNSBackup() (string, error) {
	path := s.dnsBackupPath()
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	return s.BackupDNS()
}

// ApplyDNS points the system resolver at the Causeway TUN address and records
// the method used in the backup.
func (s *Service) ApplyDNS() error {
	cfg := s.Config()
	if !cfg.DNS.Enabled || cfg.DNS.Mode != "hijack" {
		return nil
	}
	if _, err := netip.ParseAddr(cfg.DNS.DNSAddress); err != nil {
		return fmt.Errorf("DNS 地址无效: %q", cfg.DNS.DNSAddress)
	}
	if _, err := s.EnsureDNSBackup(); err != nil {
		return err
	}
	method, err := platformApplyDNS(cfg.DNS.DNSAddress)
	if err != nil {
		return err
	}
	backup, err := s.readDNSBackup()
	if err != nil {
		return err
	}
	if backup.Method == method.Method && backup.Target == method.Target {
		return nil
	}
	backup.Method, backup.Target = method.Method, method.Target
	_, err = s.writeDNSBackup(backup)
	return err
}

// RestoreDNS undoes ApplyDNS (or restores a manual snapshot on platforms
// without takeover). The backup is removed only after a successful restore,
// so the next start captures the then-current system DNS.
// RestoreDNS is the user action: it is serialized with apply/restart/stop.
func (s *Service) RestoreDNS() (string, error) {
	unlock, err := s.deployLock(true)
	if err != nil {
		return "", err
	}
	defer unlock()
	return s.RestoreDNSHook()
}

// RestoreDNSHook restores the backed-up system DNS without the deploy lock;
// it is the ExecStopPost hook, which runs inside a stop that holds it.
func (s *Service) RestoreDNSHook() (string, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	backup, err := s.readDNSBackup()
	if err != nil {
		return "", err
	}
	if len(backup.Content) == 0 {
		return "", fmt.Errorf("DNS 备份无效")
	}
	if err := platformDNSRestore(backup); err != nil {
		return "", err
	}
	platformFlushDNS()
	if err := os.Remove(s.dnsBackupPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	label := backup.Path
	if label == "" {
		label = backup.Kind
	}
	if backup.Method == "resolved" {
		label = "systemd-resolved 链路 DNS"
	}
	return fmt.Sprintf("已恢复 %s（备份时间 %s）", label, backup.CreatedAt.Format(time.RFC3339)), nil
}

func (s *Service) DNSLeakTest() (LeakResult, error) {
	result := LeakResult{OK: true}
	add := func(name, status, detail string) {
		result.Checks = append(result.Checks, LeakCheck{Name: name, OK: status != LeakFail, Status: status, Detail: detail})
		if status == LeakFail {
			result.OK = false
		}
	}
	passFail := func(ok bool) string {
		if ok {
			return LeakPass
		}
		return LeakFail
	}
	cfg := s.Config()
	service := s.dataPlaneState()
	add("causeway.service", passFail(service.OK), service.Active)
	hijack := cfg.DNS.Enabled && cfg.DNS.Mode == "hijack"
	if hijack {
		add("DNS 接管配置", LeakPass, cfg.DNS.TUNAddress+" → "+cfg.DNS.DNSAddress)
	} else {
		add("DNS 接管配置", LeakFail, "DNS 接管未启用")
	}
	runtimePath := s.Store.Paths.Runtime("config.json")
	if data, err := os.ReadFile(runtimePath); err != nil {
		add("运行配置 TUN 接管", LeakFail, err.Error())
	} else {
		add("运行配置 TUN 接管", passFail(runtimeHasDNSHijack(data)), runtimePath)
	}
	if hijack {
		status, detail := platformDNSRouted(cfg.DNS.DNSAddress)
		add("系统 DNS 指向 TUN", status, detail)
	}
	unwired := func(name string, enabled bool) {
		if enabled {
			add(name, LeakUnverified, "已勾选，但当前运行时尚未实现该保护")
		} else {
			add(name, LeakUnverified, "未启用")
		}
	}
	unwired("DoT 阻断", cfg.DNS.BlockDoT)
	unwired("已知 DoH 阻断", cfg.DNS.BlockKnownDoH)
	unwired("失败关闭", cfg.DNS.FailClosed)
	return result, nil
}

// runtimeHasDNSHijack reports whether the generated runtime has a TUN inbound
// in DNS hijack mode.
func runtimeHasDNSHijack(data []byte) bool {
	var runtime struct {
		Inbounds []struct {
			Type    string `json:"type"`
			DNSMode string `json:"dns_mode"`
		} `json:"inbounds"`
	}
	if json.Unmarshal(data, &runtime) != nil {
		return false
	}
	for _, inbound := range runtime.Inbounds {
		if inbound.Type == "tun" && inbound.DNSMode == "hijack" {
			return true
		}
	}
	return false
}

//go:build windows

package app

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

func powershell(script string) (string, error) {
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func platformDNSBackup() (dnsBackup, error) {
	out, err := powershell(`Get-DnsClientServerAddress -AddressFamily IPv4 | Select-Object InterfaceAlias,ServerAddresses | ConvertTo-Json -Compress`)
	if err != nil {
		return dnsBackup{}, fmt.Errorf("读取 Windows DNS: %w", err)
	}
	if out == "" || out == "null" {
		return dnsBackup{}, fmt.Errorf("没有可备份的 DNS")
	}
	return dnsBackup{Kind: "windows-dnsclient", Content: []byte(out)}, nil
}

func platformApplyDNS(address string) error {
	return fmt.Errorf("DNS 系统接管当前仅支持 Linux")
}

func platformDNSRestore(backup dnsBackup) error {
	var entries []struct {
		InterfaceAlias  string
		ServerAddresses []string
	}
	if err := json.Unmarshal(backup.Content, &entries); err != nil {
		return err
	}
	var firstErr error
	for _, entry := range entries {
		alias := strings.ReplaceAll(entry.InterfaceAlias, "'", "''")
		var script string
		if len(entry.ServerAddresses) == 0 {
			script = fmt.Sprintf("Set-DnsClientServerAddress -InterfaceAlias '%s' -ResetServerAddresses", alias)
		} else {
			quoted := make([]string, 0, len(entry.ServerAddresses))
			for _, server := range entry.ServerAddresses {
				quoted = append(quoted, "'"+strings.ReplaceAll(server, "'", "''")+"'")
			}
			script = fmt.Sprintf("Set-DnsClientServerAddress -InterfaceAlias '%s' -ServerAddresses %s",
				alias, strings.Join(quoted, ","))
		}
		if _, err := powershell(script); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func platformFlushDNS() {
	_ = exec.Command("ipconfig", "/flushdns").Run()
}

func platformNameserver() string {
	out, err := powershell(`(Get-DnsClientServerAddress -AddressFamily IPv4 | Where-Object {$_.ServerAddresses} | Select-Object -First 1).ServerAddresses -join ','`)
	if err != nil {
		return ""
	}
	if i := strings.IndexByte(out, ','); i >= 0 {
		out = out[:i]
	}
	return strings.TrimSpace(out)
}

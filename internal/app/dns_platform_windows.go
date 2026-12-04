//go:build windows

package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"unicode/utf16"
)

func powershell(script string) (string, error) {
	return powershellEnv(script, nil)
}

// powershellEnv runs a fixed script. Data never becomes part of the script
// text: it is passed in environment variables and read with $env:NAME, and
// the script itself is sent as -EncodedCommand (UTF-16LE base64) so command
// line quoting cannot change it.
func powershellEnv(script string, env []string) (string, error) {
	encoded := utf16.Encode([]rune(script))
	raw := make([]byte, 0, len(encoded)*2)
	for _, unit := range encoded {
		raw = append(raw, byte(unit), byte(unit>>8))
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw))
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

const restoreDNSScript = `$ErrorActionPreference = 'Stop'
$entries = @($env:CAUSEWAY_DNS_RESTORE | ConvertFrom-Json)
$failed = @()
foreach ($entry in $entries) {
  try {
    $servers = @($entry.ServerAddresses | Where-Object { $_ })
    if ($servers.Count -eq 0) {
      Set-DnsClientServerAddress -InterfaceAlias $entry.InterfaceAlias -ResetServerAddresses
    } else {
      Set-DnsClientServerAddress -InterfaceAlias $entry.InterfaceAlias -ServerAddresses $servers
    }
  } catch {
    $failed += ($entry.InterfaceAlias + ': ' + $_.Exception.Message)
  }
}
if ($failed.Count -gt 0) {
  [Console]::Error.WriteLine(($failed -join '; '))
  exit 1
}`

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

func platformApplyDNS(address string) (dnsMethod, error) {
	return dnsMethod{}, fmt.Errorf("DNS 系统接管当前仅支持 Linux")
}

// platformDNSRouted cannot be verified here: the system resolver is not
// changed, and only queries that enter the TUN are hijacked.
func platformDNSRouted(address string) (string, string) {
	return LeakUnverified, "Windows 不修改系统 DNS，仅依赖 TUN 劫持进入隧道的 53 端口查询；当前 DNS " + platformNameserver()
}

func platformDNSRestore(backup dnsBackup) error {
	entries, err := parseWindowsDNSBackup(backup.Content)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if out, err := powershellEnv(restoreDNSScript, []string{"CAUSEWAY_DNS_RESTORE=" + string(payload)}); err != nil {
		return fmt.Errorf("恢复 Windows DNS 失败: %w: %s", err, out)
	}
	return nil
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

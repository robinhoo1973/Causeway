//go:build linux

package app

import (
	"fmt"
	"os"
	"strings"

	"github.com/robinhoo1973/causeway/internal/platform"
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

func platformDNSRestore(backup dnsBackup) error {
	if backup.Path == "" || len(backup.Content) == 0 {
		return fmt.Errorf("DNS 备份无效")
	}
	return os.WriteFile(backup.Path, backup.Content, os.FileMode(backup.Mode))
}

func platformFlushDNS() {
	if platform.HasCommand("resolvectl") {
		_ = platform.CommandVersion("resolvectl", "flush-caches")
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

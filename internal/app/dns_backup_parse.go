package app

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"unicode"
)

type windowsDNSEntry struct {
	InterfaceAlias  string
	ServerAddresses []string
}

// parseWindowsDNSBackup accepts both the array and the single-object form that
// ConvertTo-Json produces, and rejects anything that is not a plain interface
// alias with literal IP addresses.
func parseWindowsDNSBackup(content []byte) ([]windowsDNSEntry, error) {
	var entries []windowsDNSEntry
	if err := json.Unmarshal(content, &entries); err != nil {
		var single windowsDNSEntry
		if err2 := json.Unmarshal(content, &single); err2 != nil {
			return nil, fmt.Errorf("DNS 备份格式无效: %w", err)
		}
		entries = []windowsDNSEntry{single}
	}
	for index, entry := range entries {
		alias := entry.InterfaceAlias
		if alias == "" || len(alias) > 256 || strings.IndexFunc(alias, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("DNS 备份中的接口名无效: %q", alias)
		}
		for _, server := range entry.ServerAddresses {
			if _, err := netip.ParseAddr(server); err != nil {
				return nil, fmt.Errorf("DNS 备份中的地址无效: %q", server)
			}
		}
		entries[index] = entry
	}
	return entries, nil
}

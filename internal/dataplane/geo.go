package dataplane

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/oschwald/maxminddb-golang"
	"github.com/sagernet/sing-box/common/geosite"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func writeRuleSet(path string, rule option.DefaultHeadlessRule) (int64, error) {
	compat := option.PlainRuleSetCompat{Version: C.RuleSetVersion2}
	compat.Options.Rules = []option.HeadlessRule{{
		Type:           C.RuleTypeDefault,
		DefaultOptions: rule,
	}}
	data, err := json.MarshalIndent(compat, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return 0, err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o640); err != nil {
		return 0, err
	}
	count := int64(len(rule.Domain) + len(rule.DomainSuffix) + len(rule.DomainKeyword) + len(rule.DomainRegex) + len(rule.IPCIDR))
	return count, nil
}

// ExportGeoSite converts a sing-geosite database category into a rule-set.
func ExportGeoSite(dbPath, category, output string) (int64, error) {
	reader, _, err := geosite.Open(dbPath)
	if err != nil {
		return 0, err
	}
	items, err := reader.Read(category)
	if err != nil {
		return 0, err
	}
	rule := geosite.Compile(items)
	headless := option.DefaultHeadlessRule{
		Domain:        rule.Domain,
		DomainSuffix:  rule.DomainSuffix,
		DomainKeyword: rule.DomainKeyword,
		DomainRegex:   rule.DomainRegex,
	}
	return writeRuleSet(output, headless)
}

// ExportGeoIP converts a sing-geoip country database into a CIDR rule-set.
func ExportGeoIP(dbPath, country, output string) (int64, error) {
	db, err := maxminddb.Open(dbPath)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	networks := db.Networks(maxminddb.SkipAliasedNetworks)
	country = strings.ToLower(country)
	var ipNets []string
	var ipNet *net.IPNet
	var code string
	for networks.Next() {
		ipNet, err = networks.Network(&code)
		if err != nil {
			return 0, err
		}
		if strings.EqualFold(code, country) {
			ipNets = append(ipNets, ipNet.String())
		}
	}
	if len(ipNets) == 0 {
		return 0, fmt.Errorf("GeoIP country not found: %s", country)
	}
	return writeRuleSet(output, option.DefaultHeadlessRule{IPCIDR: ipNets})
}

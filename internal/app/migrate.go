package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/robinhoo1973/causeway/internal/core"
)

func (s *Service) MigrateLegacy() (string, error) {
	legacy := "/etc/sing-box"
	trojanPath := filepath.Join(legacy, "trojan.json")
	data, err := os.ReadFile(trojanPath)
	if err != nil {
		return "", fmt.Errorf("读取旧配置失败: %w", err)
	}
	var raw struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return "", fmt.Errorf("解析旧配置失败: %w", err)
	}
	var trojan map[string]any
	for _, outbound := range raw.Outbounds {
		if outbound["type"] == "trojan" {
			trojan = outbound
			break
		}
	}
	if trojan == nil {
		return "", fmt.Errorf("旧配置中没有 Trojan outbound")
	}
	node := core.Node{
		Protocol: "trojan",
		Name:     stringValue(trojan["tag"]),
		Server:   stringValue(trojan["server"]),
		Port:     intValue(trojan["server_port"]),
		Password: stringValue(trojan["password"]),
	}
	if tls, ok := trojan["tls"].(map[string]any); ok {
		node.TLS.ServerName = stringValue(tls["server_name"])
		if utls, ok := tls["utls"].(map[string]any); ok {
			node.TLS.Fingerprint = stringValue(utls["fingerprint"])
		}
		if alpn, ok := tls["alpn"].([]any); ok {
			for _, item := range alpn {
				if value, ok := item.(string); ok {
					node.TLS.ALPN = append(node.TLS.ALPN, value)
				}
			}
		}
	}
	if transport, ok := trojan["transport"].(map[string]any); ok {
		node.Transport.Type = stringValue(transport["type"])
		node.Transport.Path = stringValue(transport["path"])
		node.Transport.ServiceName = stringValue(transport["service_name"])
		node.Transport.EarlyData = intValue(transport["max_early_data"])
		node.Transport.EarlyHeader = stringValue(transport["early_data_header_name"])
		if headers, ok := transport["headers"].(map[string]any); ok {
			node.Transport.Host = stringValue(headers["Host"])
		}
	}
	upstream := core.DefaultUpstream()
	if detour := stringValue(trojan["detour"]); detour != "" {
		for _, outbound := range raw.Outbounds {
			if stringValue(outbound["tag"]) == detour {
				upstream.Host = stringValue(outbound["server"])
				upstream.Port = intValue(outbound["server_port"])
				if upstream.Host != "" {
					upstream.ProbeURL = fmt.Sprintf("http://%s:%d", upstream.Host, upstream.Port)
				}
				break
			}
		}
	}
	readRuleFile := func(name string) []string {
		data, err := os.ReadFile(filepath.Join(legacy, name))
		if err != nil {
			return nil
		}
		var out []string
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
			if line != "" {
				out = append(out, line)
			}
		}
		return out
	}
	node, err = prepareNode(node)
	if err != nil {
		return "", err
	}
	if err := core.ValidateNodeCredentials(node); err != nil {
		return "", err
	}
	policy := core.UserPolicy{
		Domains: map[core.Action][]string{
			core.ActionProxy:  readRuleFile("wsl-trojan-domains.conf"),
			core.ActionDirect: readRuleFile("wsl-bypass-domains.conf"),
		},
		IPs: map[core.Action][]string{
			core.ActionProxy:  readRuleFile("wsl-trojan-ips.conf"),
			core.ActionDirect: readRuleFile("wsl-bypass-ips.conf"),
		},
		RuleSets: map[core.Action][]string{},
	}
	var cfg *core.Config
	if err := s.update(func(next *core.Config) error {
		next.Node = node
		upsertNode(next, node)
		next.Upstream = upstream
		next.Split.Policy = policy
		cfg = next
		return nil
	}); err != nil {
		return "", err
	}
	return fmt.Sprintf("已迁移：%s:%d；上游 %s:%d；规则 %d 条",
		node.Server, node.Port, upstream.Host, upstream.Port,
		len(cfg.Split.Policy.Domains[core.ActionProxy])+len(cfg.Split.Policy.Domains[core.ActionDirect])+
			len(cfg.Split.Policy.IPs[core.ActionProxy])+len(cfg.Split.Policy.IPs[core.ActionDirect])), nil
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func intValue(value any) int {
	switch number := value.(type) {
	case float64:
		return int(number)
	case int:
		return number
	case json.Number:
		parsed, _ := number.Int64()
		return int(parsed)
	default:
		return 0
	}
}

package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/robinhoo1973/causeway/internal/platform"

	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/core"
)

const maxSourceBytes = 64 << 20

var sourceDomainRE = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$`)

type ruleSetFile struct {
	Version int                   `json:"version"`
	Rules   []map[string][]string `json:"rules"`
}

func (s *Service) UpdateSources(ctx context.Context) (string, error) {
	cfg := s.Config()
	policy := cfg.Bridge.Policies[s.NetworkMode()]
	useProxy := false
	if policy.Exit == core.ExitCompany {
		if probe, err := s.ProbeUpstream(); err == nil && probe.OK {
			useProxy = true
		}
	}
	client := sourceHTTPClient(cfg.Upstream, useProxy)
	grouped := map[core.SourceCategory][]*core.Source{}
	for i := range cfg.Sources.Sources {
		source := &cfg.Sources.Sources[i]
		if source.Enabled {
			grouped[source.Category] = append(grouped[source.Category], source)
		}
	}
	changed, unchanged, failed, standby := 0, 0, 0, 0
	for _, category := range core.SourceCategories {
		sources := grouped[category]
		if len(sources) == 0 {
			continue
		}
		if category == core.SourceGeoIP || category == core.SourceGeoSite {
			c, u, f, st, _ := s.updateGeoCategory(ctx, client, s.Store.Paths.StateDir, category, sources)
			changed += c
			unchanged += u
			failed += f
			standby += st
			continue
		}
		c, u, f, _ := s.updateTextCategory(ctx, client, s.Store.Paths.StateDir, category, sources)
		changed += c
		unchanged += u
		failed += f
	}
	s.mu.Lock()
	s.cfg.Sources = cfg.Sources
	err := s.Store.Save(s.cfg)
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	message := fmt.Sprintf("更新完成：%d 个来源变化，%d 个未变化", changed, unchanged)
	if standby > 0 {
		message += fmt.Sprintf("，%d 个备用源未使用", standby)
	}
	if failed > 0 {
		message += fmt.Sprintf("，%d 个失败", failed)
		return message, fmt.Errorf("%d 个来源更新失败", failed)
	}
	return message, nil
}

func (s *Service) updateTextCategory(ctx context.Context, client *http.Client, stateDir string, category core.SourceCategory, sources []*core.Source) (changed, unchanged, failed int, err error) {
	merged := map[string]struct{}{}
	downloaded := make([]*core.Source, 0, len(sources))
	for _, source := range sources {
		data, fetchErr := fetch(ctx, client, source.URL)
		if fetchErr != nil {
			source.Status = "failed"
			source.Error = fetchErr.Error()
			failed++
			continue
		}
		var values []string
		switch category {
		case core.SourceChnroute, core.SourceChnroute6:
			values = parseCIDRs(string(data))
		default:
			values = parseDomains(string(data))
		}
		if len(values) == 0 {
			source.Status = "failed"
			source.Error = "没有解析到有效条目"
			failed++
			continue
		}
		source.Size = int64(len(data))
		source.Count = int64(len(values))
		source.Error = ""
		downloaded = append(downloaded, source)
		for _, value := range values {
			merged[value] = struct{}{}
		}
	}
	if len(downloaded) == 0 {
		return 0, 0, failed, nil
	}
	values := make([]string, 0, len(merged))
	for value := range merged {
		values = append(values, value)
	}
	sort.Strings(values)
	ruleKey := "domain_suffix"
	if category == core.SourceChnroute || category == core.SourceChnroute6 {
		ruleKey = "ip_cidr"
	}
	payload, marshalErr := json.MarshalIndent(ruleSetFile{
		Version: 1,
		Rules:   []map[string][]string{{ruleKey: values}},
	}, "", "  ")
	if marshalErr != nil {
		markSourceFailures(downloaded, marshalErr)
		return 0, 0, failed + len(downloaded), marshalErr
	}
	payload = append(payload, '\n')
	dir := filepath.Join(stateDir, "rulesets")
	if mkErr := os.MkdirAll(dir, 0o750); mkErr != nil {
		markSourceFailures(downloaded, mkErr)
		return 0, 0, failed + len(downloaded), mkErr
	}
	path := filepath.Join(dir, string(category)+".json")
	previous, readErr := os.ReadFile(path)
	if readErr == nil && bytes.Equal(previous, payload) {
		for _, source := range downloaded {
			source.Status = "unchanged"
		}
		return 0, len(downloaded), failed, nil
	}
	if writeErr := config.AtomicWrite(path, payload, 0o640); writeErr != nil {
		markSourceFailures(downloaded, writeErr)
		return 0, 0, failed + len(downloaded), writeErr
	}
	now := time.Now()
	for _, source := range downloaded {
		source.Status = "ready"
		source.UpdatedAt = now
	}
	return len(downloaded), 0, failed, nil
}

func markSourceFailures(sources []*core.Source, err error) {
	for _, source := range sources {
		source.Status = "failed"
		source.Error = err.Error()
	}
}

func (s *Service) updateGeoCategory(ctx context.Context, client *http.Client, stateDir string, category core.SourceCategory, sources []*core.Source) (changed, unchanged, failed, standby int, err error) {
	engine := platform.DetectEngine("")
	if engine == "" {
		err = fmt.Errorf("未找到 sing-box，无法转换 Geo 数据")
		markSourceFailures(sources, err)
		return 0, 0, len(sources), 0, err
	}
	geoDir := filepath.Join(stateDir, "geo")
	ruleDir := filepath.Join(stateDir, "rulesets")
	if mkErr := os.MkdirAll(geoDir, 0o750); mkErr != nil {
		markSourceFailures(sources, mkErr)
		return 0, 0, len(sources), 0, mkErr
	}
	if mkErr := os.MkdirAll(ruleDir, 0o750); mkErr != nil {
		markSourceFailures(sources, mkErr)
		return 0, 0, len(sources), 0, mkErr
	}
	dbPath := filepath.Join(geoDir, string(category)+".db")
	previousDB, _ := os.ReadFile(dbPath)
	for index, source := range sources {
		data, fetchErr := fetch(ctx, client, source.URL)
		if fetchErr != nil {
			source.Status = "failed"
			source.Error = fetchErr.Error()
			failed++
			continue
		}
		if len(data) == 0 {
			source.Status = "failed"
			source.Error = "空 Geo 数据"
			failed++
			continue
		}
		source.Size = int64(len(data))
		source.Error = ""
		if len(previousDB) > 0 && bytes.Equal(previousDB, data) {
			source.Status = "unchanged"
			markStandby(sources[index+1:])
			return 0, 1, failed, len(sources) - index - 1, nil
		}
		if writeErr := config.AtomicWrite(dbPath, data, 0o640); writeErr != nil {
			source.Status = "failed"
			source.Error = writeErr.Error()
			failed++
			continue
		}
		count, exportErr := exportGeoRules(ctx, engine, category, dbPath, ruleDir)
		if exportErr != nil {
			source.Status = "failed"
			source.Error = exportErr.Error()
			failed++
			restoreGeoDB(dbPath, previousDB)
			continue
		}
		source.Status = "ready"
		source.Count = count
		source.UpdatedAt = time.Now()
		markStandby(sources[index+1:])
		return 1, 0, failed, len(sources) - index - 1, nil
	}
	return 0, 0, failed, 0, nil
}

func markStandby(sources []*core.Source) {
	for _, source := range sources {
		source.Status = "standby"
		source.Error = ""
	}
}

func restoreGeoDB(path string, data []byte) {
	if len(data) == 0 {
		_ = os.Remove(path)
		return
	}
	_ = config.AtomicWrite(path, data, 0o640)
}

type geoExport struct {
	kind, category, output string
}

func geoExports(category core.SourceCategory) []geoExport {
	if category == core.SourceGeoSite {
		return []geoExport{
			{"geosite", "cn", "geosite-cn.json"},
			{"geosite", "geolocation-!cn", "geosite-geolocation-!cn.json"},
			{"geosite", "category-ads-all", "geosite-ads.json"},
		}
	}
	return []geoExport{{"geoip", "cn", "geoip-cn.json"}}
}

func exportGeoRules(ctx context.Context, engine string, category core.SourceCategory, dbPath, ruleDir string) (int64, error) {
	tmpDir, err := os.MkdirTemp(ruleDir, ".geo-export-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmpDir)
	exports := geoExports(category)
	var count int64
	for _, item := range exports {
		tmpOutput := filepath.Join(tmpDir, item.output)
		cmd := exec.CommandContext(ctx, engine, item.kind, "export", item.category, "-f", dbPath, "-o", tmpOutput)
		if out, err := cmd.CombinedOutput(); err != nil {
			return 0, fmt.Errorf("转换 %s 失败: %s", item.category, strings.TrimSpace(string(out)))
		}
		count += countRuleSet(tmpOutput)
	}
	for _, item := range exports {
		if err := os.Rename(filepath.Join(tmpDir, item.output), filepath.Join(ruleDir, item.output)); err != nil {
			return 0, err
		}
	}
	return count, nil
}

func sourceHTTPClient(up core.Upstream, useProxy bool) *http.Client {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		Proxy:           http.ProxyFromEnvironment,
	}
	if useProxy && up.Host != "" && up.Port > 0 {
		if u, err := url.Parse(fmt.Sprintf("http://%s:%d", up.Host, up.Port)); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{
		Timeout:   120 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" {
				return fmt.Errorf("拒绝非 HTTPS 重定向")
			}
			if len(via) > 5 {
				return fmt.Errorf("重定向次数过多")
			}
			return nil
		},
	}
}

func countRuleSet(path string) int64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var payload struct {
		Rules []map[string][]string `json:"rules"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return 0
	}
	var count int64
	for _, rule := range payload.Rules {
		for _, values := range rule {
			count += int64(len(values))
		}
	}
	return count
}

func fetch(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	if _, ok := core.NormalizeURL(rawURL); !ok {
		return nil, fmt.Errorf("只允许 HTTPS URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Causeway/0.1")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSourceBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSourceBytes {
		return nil, fmt.Errorf("文件超过 64 MiB")
	}
	return data, nil
}

func parseCIDRs(text string) []string {
	seen := map[string]bool{}
	var out []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(strings.SplitN(scanner.Text(), "#", 2)[0])
		for _, value := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
			if strings.Contains(value, ".") {
				if _, network, err := net.ParseCIDR(value); err == nil {
					normalized := network.String()
					if !seen[normalized] {
						seen[normalized] = true
						out = append(out, normalized)
					}
				}
			} else if strings.Contains(value, ":") {
				if _, network, err := net.ParseCIDR(value); err == nil {
					normalized := network.String()
					if !seen[normalized] {
						seen[normalized] = true
						out = append(out, normalized)
					}
				}
			}
		}
	}
	return out
}

func parseDomains(text string) []string {
	seen := map[string]bool{}
	var out []string
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(strings.SplitN(scanner.Text(), "#", 2)[0])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "server=/") {
			parts := strings.Split(line, "/")
			if len(parts) > 1 {
				line = parts[1]
			}
		}
		line = strings.TrimPrefix(line, "||")
		line = strings.TrimSuffix(line, "^")
		for _, value := range strings.Fields(line) {
			value = strings.TrimPrefix(value, "*.")
			value = strings.TrimPrefix(value, ".")
			value = strings.ToLower(strings.TrimSuffix(value, "."))
			if value == "" || strings.ContainsAny(value, "/:") {
				continue
			}
			if net.ParseIP(value) != nil {
				continue
			}
			if len(value) > 253 || !sourceDomainRE.MatchString(value) {
				continue
			}
			if !seen[value] {
				seen[value] = true
				out = append(out, value)
			}
		}
	}
	return out
}

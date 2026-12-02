package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/platform"
	appversion "github.com/robinhoo1973/causeway/internal/version"
)

type Service struct {
	mu    sync.RWMutex
	Store *config.Store
	cfg   *core.Config
	err   error
}

type ServiceStatus struct {
	Version        string                  `json:"version"`
	Build          string                  `json:"build"`
	Platform       string                  `json:"platform"`
	Engine         string                  `json:"engine"`
	EngineVersion  string                  `json:"engine_version"`
	Node           core.NodeView           `json:"node"`
	NodeConfigured bool                    `json:"node_configured"`
	Upstream       core.Upstream           `json:"upstream"`
	Split          core.SplitConfig        `json:"split"`
	Bridge         core.BridgeConfig       `json:"bridge"`
	NetworkMode    core.NetworkMode        `json:"network_mode"`
	DNS            core.DNSConfig          `json:"dns"`
	Sources        core.SourceConfig       `json:"sources"`
	Services       []platform.ServiceState `json:"services"`
	RuntimePath    string                  `json:"runtime_path"`
	ConfigPath     string                  `json:"config_path"`
	LastError      string                  `json:"last_error,omitempty"`
}

type CheckResult struct {
	OK         bool   `json:"ok"`
	Engine     string `json:"engine"`
	Output     string `json:"output"`
	ConfigPath string `json:"config_path"`
}

func New() *Service {
	s := &Service{Store: config.New()}
	s.Reload()
	return s
}

func (s *Service) Reload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := s.Store.Load()
	s.err = err
	if cfg == nil {
		def := core.DefaultConfig()
		cfg = &def
	}
	s.cfg = cfg
}

func (s *Service) Config() *core.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, _ := json.Marshal(s.cfg)
	var out core.Config
	_ = json.Unmarshal(data, &out)
	out.Normalize()
	return &out
}

func (s *Service) Status() ServiceStatus {
	cfg := s.Config()
	engine := platform.DetectEngine("")
	version := ""
	if engine != "" {
		version = platform.CommandVersion(engine, "version")
		if version == "" {
			version = platform.CommandVersion(engine, "-v")
		}
	}
	mode := s.NetworkMode()
	services := []platform.ServiceState{
		platform.SystemctlShow("causeway.service"),
		platform.SystemctlShow("causewayd.service"),
	}
	return ServiceStatus{
		Version: appversion.Version, Build: appversion.BuildNumber(),
		Platform: platform.Label(), Engine: engine, EngineVersion: version,
		Node: cfg.Node.View(), NodeConfigured: cfg.Node.Server != "",
		Upstream: cfg.Upstream, Split: cfg.Split, Bridge: cfg.Bridge,
		NetworkMode: mode, DNS: cfg.DNS, Sources: cfg.Sources,
		Services:    services,
		RuntimePath: s.Store.Paths.Runtime("config.json"),
		ConfigPath:  s.Store.Paths.ConfigFile(),
		LastError:   errorString(s.err),
	}
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *Service) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Store.Save(s.cfg); err != nil {
		return err
	}
	s.err = nil
	return nil
}

func (s *Service) ImportNode(raw string) (core.NodeView, error) {
	result, err := core.ParseNodeURL(raw)
	if err != nil {
		return core.NodeView{}, err
	}
	s.mu.Lock()
	s.cfg.Node = result.Node
	s.mu.Unlock()
	if err := s.Save(); err != nil {
		return core.NodeView{}, err
	}
	return result.Node.View(), nil
}

func (s *Service) SaveNode(node core.Node) (core.NodeView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if node.Protocol == "" {
		node.Protocol = s.cfg.Node.Protocol
	}
	if node.Protocol == "" {
		node.Protocol = "trojan"
	}
	if node.Password == "" || node.Password == "***" {
		node.Password = s.cfg.Node.Password
	}
	if node.UUID == "" || node.UUID == "***" {
		node.UUID = s.cfg.Node.UUID
	}
	if node.Method == "" {
		node.Method = s.cfg.Node.Method
	}
	if node.Port < 1 || node.Port > 65535 {
		return core.NodeView{}, fmt.Errorf("端口必须在 1-65535 之间")
	}
	if node.Server == "" || (node.Password == "" && node.UUID == "") {
		return core.NodeView{}, fmt.Errorf("服务器和凭据不能为空")
	}
	s.cfg.Node = node
	if err := s.Store.Save(s.cfg); err != nil {
		return core.NodeView{}, err
	}
	return node.View(), nil
}

func (s *Service) SaveUpstream(up core.Upstream) error {
	s.mu.Lock()
	s.cfg.Upstream = up
	s.mu.Unlock()
	return s.Save()
}

func (s *Service) SaveSplit(split core.SplitConfig) error {
	s.mu.Lock()
	s.cfg.Split = split
	s.mu.Unlock()
	return s.Save()
}

func (s *Service) SaveBridge(bridge core.BridgeConfig) error {
	s.mu.Lock()
	s.cfg.Bridge = bridge
	s.mu.Unlock()
	return s.Save()
}

func (s *Service) SaveDNS(dns core.DNSConfig) error {
	s.mu.Lock()
	s.cfg.DNS = dns
	s.mu.Unlock()
	return s.Save()
}

func (s *Service) SaveSources(sources core.SourceConfig) error {
	s.mu.Lock()
	s.cfg.Sources = sources
	s.mu.Unlock()
	return s.Save()
}

func (s *Service) NetworkMode() core.NetworkMode {
	data, err := os.ReadFile(s.Store.Paths.State("network.json"))
	if err != nil {
		return core.NetworkOffice
	}
	var state struct {
		Mode core.NetworkMode `json:"mode"`
	}
	if json.Unmarshal(data, &state) != nil || !state.Mode.Valid() {
		return core.NetworkOffice
	}
	return state.Mode
}

func (s *Service) SetNetworkMode(mode core.NetworkMode) error {
	if !mode.Valid() {
		return fmt.Errorf("invalid network mode")
	}
	data, _ := json.MarshalIndent(map[string]any{"mode": mode, "updated_at": time.Now()}, "", "  ")
	return config.AtomicWrite(s.Store.Paths.State("network.json"), data, 0o600)
}

func (s *Service) TrustNetwork(mode core.NetworkMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Bridge.Trusted == nil {
		s.cfg.Bridge.Trusted = map[core.NetworkMode][]string{}
	}
	fingerprint := "current"
	if data, err := os.ReadFile(s.Store.Paths.State("fingerprint")); err == nil {
		if value := strings.TrimSpace(string(data)); value != "" {
			fingerprint = value
		}
	}
	for _, existing := range s.cfg.Bridge.Trusted[mode] {
		if existing == fingerprint {
			return nil
		}
	}
	s.cfg.Bridge.Trusted[mode] = append(s.cfg.Bridge.Trusted[mode], fingerprint)
	return s.Store.Save(s.cfg)
}

func (s *Service) BuildRuntime() (string, []byte, error) {
	cfg := s.Config()
	opts := core.RuntimeOptions{StateDir: s.Store.Paths.StateDir, NetworkMode: s.NetworkMode()}
	data, err := core.MarshalRuntimeConfig(cfg, opts)
	if err != nil {
		return "", nil, err
	}
	path, err := s.Store.WriteRuntime("config.json", append(data, '\n'))
	if err != nil {
		return "", nil, err
	}
	return path, data, nil
}

func (s *Service) TestNode() (CheckResult, error) {
	cfg := s.Config()
	data, err := core.MarshalRuntimeConfig(cfg, core.RuntimeOptions{
		StateDir: s.Store.Paths.StateDir, NetworkMode: s.NetworkMode(),
	})
	if err != nil {
		return CheckResult{}, err
	}
	dir, err := os.MkdirTemp("", "causeway-test-")
	if err != nil {
		return CheckResult{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "config.json")
	if err := config.AtomicWrite(path, append(data, '\n'), 0o600); err != nil {
		return CheckResult{}, err
	}
	engine := platform.DetectEngine("")
	if engine == "" {
		return CheckResult{OK: false, Engine: "", Output: "未安装 sing-box", ConfigPath: path}, nil
	}
	output, err := platform.RunCheck(engine, path)
	result := CheckResult{OK: err == nil, Engine: engine, Output: output, ConfigPath: path}
	if err != nil && output == "" {
		result.Output = err.Error()
	}
	return result, nil
}

type ApplyResult struct {
	OK          bool   `json:"ok"`
	ConfigPath  string `json:"config_path"`
	RuntimePath string `json:"runtime_path"`
	Message     string `json:"message"`
}

func (s *Service) Apply() (ApplyResult, error) {
	if s.Config().DNS.Enabled {
		_, _ = s.BackupDNS()
	}
	backup, err := s.Store.Backup("apply")
	if err != nil {
		return ApplyResult{}, err
	}
	runtimePath, _, err := s.BuildRuntime()
	if err != nil {
		return ApplyResult{}, err
	}
	state := platform.SystemctlShow("causeway.service")
	if state.Load == "loaded" {
		if err := platform.Systemctl("restart", "causeway.service"); err != nil {
			return ApplyResult{OK: false, RuntimePath: runtimePath, ConfigPath: s.Store.Paths.ConfigFile(), Message: err.Error()}, err
		}
	}
	message := "配置已保存并写入运行文件"
	if state.Load == "loaded" {
		message = "配置已保存，causeway.service 已重启"
	}
	if backup != "" {
		message += "；备份 " + filepath.Base(backup)
	}
	return ApplyResult{
		OK: true, ConfigPath: s.Store.Paths.ConfigFile(),
		RuntimePath: runtimePath, Message: message,
	}, nil
}

func (s *Service) RestartService(name string) error {
	if name == "" {
		name = "causeway.service"
	}
	return platform.Systemctl("restart", name)
}

func (s *Service) Logs(lines int) (string, error) {
	if lines <= 0 {
		lines = 80
	}
	if _, err := exec.LookPath("journalctl"); err != nil {
		return "", fmt.Errorf("当前平台没有 journalctl")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "journalctl", "-u", "causeway.service", "-n", strconv.Itoa(lines), "--no-pager")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return "", err
	}
	return string(out), nil
}

func (s *Service) StopService() error {
	return platform.Systemctl("stop", "causeway.service")
}

func (s *Service) RefreshSources() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return s.UpdateSources(ctx)
}

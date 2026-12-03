package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/dataplane"
	"github.com/robinhoo1973/causeway/internal/langateway"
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
	Nodes          []core.NodeView         `json:"nodes"`
	NodeConfigured bool                    `json:"node_configured"`
	Upstream       core.Upstream           `json:"upstream"`
	Split          core.SplitConfig        `json:"split"`
	Bridge         core.BridgeConfig       `json:"bridge"`
	NetworkMode    core.NetworkMode        `json:"network_mode"`
	DNS            core.DNSConfig          `json:"dns"`
	LANGateway     langateway.Status       `json:"lan_gateway"`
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
	engine := "embedded sing-box"
	version := "sing-box " + dataplane.EmbeddedVersion
	mode := s.NetworkMode()
	services := s.serviceStates()
	lanStatus := langateway.Inspect(cfg.LANGateway, cfg.DNS)
	if lanStatus.Enabled {
		if cfg.Node.Server == "" {
			lanStatus.Healthy = false
			lanStatus.LastError = "未配置节点"
		} else {
			for _, service := range services {
				if service.Name == "causeway.service" && !service.OK {
					lanStatus.Healthy = false
					lanStatus.LastError = "causeway.service 未运行"
				}
			}
		}
	}
	return ServiceStatus{
		Version: appversion.Version, Build: appversion.BuildNumber(),
		Platform: platform.Label(), Engine: engine, EngineVersion: version,
		Node: cfg.Node.View(), Nodes: cfg.NodeViews(), NodeConfigured: cfg.Node.Server != "",
		Upstream: cfg.Upstream, Split: cfg.Split, Bridge: cfg.Bridge,
		NetworkMode: mode, DNS: cfg.DNS, LANGateway: lanStatus, Sources: cfg.Sources,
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
	if strings.TrimSpace(result.Node.Name) == "" {
		result.Node.Name = fmt.Sprintf("%s:%d", result.Node.Server, result.Node.Port)
	}
	s.mu.Lock()
	s.cfg.Node = result.Node
	s.upsertNodeLocked(result.Node)
	err = s.Store.Save(s.cfg)
	s.mu.Unlock()
	if err != nil {
		return core.NodeView{}, err
	}
	return result.Node.View(), nil
}

// Nodes returns every saved node, masked for display.
func (s *Service) Nodes() []core.NodeView {
	return s.Config().NodeViews()
}

// ActivateNode makes a saved node the active outbound.
func (s *Service) ActivateNode(name string) (core.NodeView, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return core.NodeView{}, fmt.Errorf("节点名称不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, node := range s.cfg.Nodes {
		if node.Name == name || node.Key() == name {
			s.cfg.Node = node
			if err := s.Store.Save(s.cfg); err != nil {
				return core.NodeView{}, err
			}
			return node.View(), nil
		}
	}
	return core.NodeView{}, fmt.Errorf("未找到节点: %s", name)
}

// ImportNodes merges a batch of nodes into the saved library.
func (s *Service) ImportNodes(nodes []core.Node) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	added := 0
	for _, node := range nodes {
		node.Name = strings.TrimSpace(node.Name)
		node.Protocol = strings.ToLower(strings.TrimSpace(node.Protocol))
		if node.Name == "" {
			node.Name = fmt.Sprintf("%s:%d", node.Server, node.Port)
		}
		node.Server = strings.TrimSpace(node.Server)
		if node.Protocol == "" {
			node.Protocol = "trojan"
		}
		if node.Server == "" || node.Port < 1 || node.Port > 65535 {
			return added, fmt.Errorf("节点 %q 的服务器或端口无效", node.Name)
		}
		if !supportedProtocol(node.Protocol) {
			return added, fmt.Errorf("节点 %q 的协议不受支持: %s", node.Name, node.Protocol)
		}
		if node.Password == "" && node.UUID == "" && node.Username == "" {
			return added, fmt.Errorf("节点 %q 缺少凭据", node.Name)
		}
		key := node.Key()
		found := false
		for index := range s.cfg.Nodes {
			if s.cfg.Nodes[index].Key() == key {
				s.cfg.Nodes[index] = node
				found = true
				break
			}
		}
		if !found {
			s.cfg.Nodes = append(s.cfg.Nodes, node)
			added++
		}
	}
	if err := s.Store.Save(s.cfg); err != nil {
		return 0, err
	}
	return added, nil
}

func supportedProtocol(protocol string) bool {
	switch protocol {
	case "trojan", "vless", "vmess", "shadowsocks", "hysteria2", "tuic", "socks", "http":
		return true
	default:
		return false
	}
}

func (s *Service) upsertNodeLocked(node core.Node) {
	key := node.Key()
	for index := range s.cfg.Nodes {
		if s.cfg.Nodes[index].Key() == key {
			s.cfg.Nodes[index] = node
			return
		}
	}
	s.cfg.Nodes = append(s.cfg.Nodes, node)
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
	if strings.TrimSpace(node.Name) == "" {
		node.Name = fmt.Sprintf("%s:%d", node.Server, node.Port)
	}
	s.cfg.Node = node
	s.upsertNodeLocked(node)
	if err := s.Store.Save(s.cfg); err != nil {
		return core.NodeView{}, err
	}
	return node.View(), nil
}

// LANGatewayStatus returns the current LAN gateway inspection result.
func (s *Service) LANGatewayStatus() langateway.Status {
	cfg := s.Config()
	status := langateway.Inspect(cfg.LANGateway, cfg.DNS)
	if status.Enabled {
		if cfg.Node.Server == "" {
			status.Healthy = false
			status.LastError = "未配置节点"
		}
		if service := s.dataPlaneState(); !service.OK {
			status.Healthy = false
			status.LastError = "causeway.service 未运行"
		}
	}
	return status
}

// SaveLANGateway validates and saves the LAN gateway configuration.
func (s *Service) SaveLANGateway(gateway core.LANGatewayConfig) error {
	if err := langateway.Validate(gateway, s.Config().DNS); err != nil {
		return err
	}
	s.mu.Lock()
	s.cfg.LANGateway = gateway
	if err := s.Store.Save(s.cfg); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	if !gateway.Enabled {
		return langateway.Cleanup(gateway)
	}
	return nil
}

// ApplyLANGateway installs or removes the LAN gateway rules for the running
// data plane. It is idempotent and is called by the systemd unit.
func (s *Service) ApplyLANGateway() (langateway.Status, error) {
	cfg := s.Config()
	if !cfg.LANGateway.Enabled {
		return langateway.Inspect(cfg.LANGateway, cfg.DNS), langateway.Cleanup(cfg.LANGateway)
	}
	if tun := langateway.WaitForTUN(15 * time.Second); tun == "" {
		status := langateway.Inspect(cfg.LANGateway, cfg.DNS)
		status.LastError = "等待 TUN 接口超时"
		return status, fmt.Errorf("LAN 网关启动失败：等待 TUN 接口超时")
	}
	return langateway.Apply(cfg.LANGateway, cfg.DNS)
}

func (s *Service) CleanupLANGateway() error {
	cfg := s.Config()
	return langateway.Cleanup(cfg.LANGateway)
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
	if err := dataplane.Check(path); err != nil {
		return CheckResult{OK: false, Engine: "embedded", Output: err.Error(), ConfigPath: path}, nil
	}
	return CheckResult{OK: true, Engine: "embedded sing-box " + dataplane.EmbeddedVersion, ConfigPath: path}, nil
}

type ApplyResult struct {
	OK          bool   `json:"ok"`
	ConfigPath  string `json:"config_path"`
	RuntimePath string `json:"runtime_path"`
	Message     string `json:"message"`
}

func (s *Service) Apply() (ApplyResult, error) {
	if s.Config().DNS.Enabled {
		_, _ = s.EnsureDNSBackup()
	}
	backup, err := s.Store.Backup("apply")
	if err != nil {
		return ApplyResult{}, err
	}
	runtimePath, _, err := s.BuildRuntime()
	if err != nil {
		return ApplyResult{}, err
	}
	if err := s.restartDataPlane(); err != nil {
		return ApplyResult{OK: false, RuntimePath: runtimePath, ConfigPath: s.Store.Paths.ConfigFile(), Message: err.Error()}, err
	}
	message := "配置已保存，数据面已更新"
	if backup != "" {
		message += "；备份 " + filepath.Base(backup)
	}
	return ApplyResult{
		OK: true, ConfigPath: s.Store.Paths.ConfigFile(),
		RuntimePath: runtimePath, Message: message,
	}, nil
}

func (s *Service) RestartService(name string) error {
	if name == "" || name == "causeway.service" {
		return s.restartDataPlane()
	}
	if name == "causewayd.service" {
		return s.restartDaemon()
	}
	return nil
}

func (s *Service) Logs(lines int) (string, error) {
	return s.dataPlaneLogs(lines)
}

func (s *Service) StopService() error {
	return s.stopDataPlane()
}

func (s *Service) RefreshSources() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return s.UpdateSources(ctx)
}

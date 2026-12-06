package app

import (
	"bytes"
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

// Service owns config.json for one process. Every mutation goes through
// update(), which holds the cross-process config lock, re-reads the file,
// applies the change to a copy and only then publishes it. Concurrent writers
// therefore never lose each other's sections; two editors that each submit a
// whole section (for example two stale UIs saving Split) remain last-write-wins
// for that section.
type Service struct {
	mu        sync.Mutex
	opMu      sync.Mutex // serializes system-changing operations in this process
	sourcesMu sync.Mutex
	Store     *config.Store
	cfg       *core.Config
	raw       []byte
	stamp     fileStamp
	loaded    bool
	err       error
}

type fileStamp struct {
	exists bool
	size   int64
	mod    time.Time
}

func (a fileStamp) equal(b fileStamp) bool {
	return a.exists == b.exists && a.size == b.size && a.mod.Equal(b.mod)
}

type ServiceStatus struct {
	Version          string                  `json:"version"`
	Build            string                  `json:"build"`
	Platform         string                  `json:"platform"`
	Engine           string                  `json:"engine"`
	EngineVersion    string                  `json:"engine_version"`
	Node             core.NodeView           `json:"node"`
	Nodes            []core.NodeView         `json:"nodes"`
	NodeConfigured   bool                    `json:"node_configured"`
	Upstream         core.Upstream           `json:"upstream"`
	UpstreamInUse    bool                    `json:"upstream_in_use"`
	Split            core.SplitConfig        `json:"split"`
	Bridge           core.BridgeConfig       `json:"bridge"`
	NetworkMode      core.NetworkMode        `json:"network_mode"`
	DNS              core.DNSConfig          `json:"dns"`
	LANGateway       langateway.Status       `json:"lan_gateway"`
	LANGatewayConfig core.LANGatewayConfig   `json:"lan_gateway_config"`
	Sources          core.SourceConfig       `json:"sources"`
	Services         []platform.ServiceState `json:"services"`
	RuntimePath      string                  `json:"runtime_path"`
	ConfigPath       string                  `json:"config_path"`
	// LastError reports an unreadable or corrupt config.json. While it is
	// set, the service keeps the last good snapshot and refuses writes.
	LastError string `json:"last_error,omitempty"`
	// BackendError is set by the client when the privileged backend could not
	// be reached. The rest of the status is then empty and must not be edited.
	BackendError string `json:"backend_error,omitempty"`

	// Revisions are opaque per-section tokens for SaveSection's conflict check.
	Revisions map[string]string `json:"revisions,omitempty"`
	// Pending lists sections saved since the running runtime config was
	// published (node, upstream, split, bridge, dns, lan, sources, network).
	// They take effect on the next apply, service restart or network switch.
	Pending []string `json:"pending"`
	// AppliedAt is when the running runtime config was published (RFC 3339).
	AppliedAt string `json:"applied_at,omitempty"`
	// RunningMode is the network mode the running runtime was rendered for.
	RunningMode   core.NetworkMode `json:"running_mode,omitempty"`
	NetworkPinned bool             `json:"network_pinned,omitempty"`
	// Network is the detection state behind NetworkMode: pin, latest
	// observation, pending confirmation and a readable detail.
	Network NetworkState `json:"network"`
	// DeployWarning is set when the last start fell back to the previous
	// runtime because the saved config failed the engine check.
	DeployWarning string `json:"deploy_warning,omitempty"`
}

// Normalize fills nil maps that disappear in JSON round trips (omitempty) so
// that UI code can index them safely.
func (st *ServiceStatus) Normalize() {
	if st.Split.Policy.Domains == nil {
		st.Split.Policy.Domains = map[core.Action][]string{}
	}
	if st.Split.Policy.IPs == nil {
		st.Split.Policy.IPs = map[core.Action][]string{}
	}
	if st.Split.Policy.RuleSets == nil {
		st.Split.Policy.RuleSets = map[core.Action][]string{}
	}
	if st.Bridge.Policies == nil {
		st.Bridge.Policies = map[core.NetworkMode]core.BridgePolicy{}
	}
	if st.Bridge.Trusted == nil {
		st.Bridge.Trusted = map[core.NetworkMode][]string{}
	}
	if !st.NetworkMode.Valid() {
		st.NetworkMode = core.NetworkUnknown
	}
	// Empty lists stay lists in JSON so the web UI can iterate them.
	if st.Nodes == nil {
		st.Nodes = []core.NodeView{}
	}
	if st.Services == nil {
		st.Services = []platform.ServiceState{}
	}
	if st.Pending == nil {
		st.Pending = []string{}
	}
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

// Reload forces a re-read of config.json.
func (s *Service) Reload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.syncLocked(true)
}

func (s *Service) statConfig() fileStamp {
	info, err := os.Stat(s.Store.Paths.ConfigFile())
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{exists: true, size: info.Size(), mod: info.ModTime()}
}

// syncLocked refreshes the snapshot from disk. Size and mtime are only a hint
// to skip the read; when force is set (inside update) the content is always
// compared. A read or decode error keeps the last good snapshot and records
// the error so that writes and runtime generation are refused.
func (s *Service) syncLocked(force bool) error {
	stamp := s.statConfig()
	if !force && s.loaded && s.err == nil && stamp.equal(s.stamp) {
		return nil
	}
	raw, err := s.Store.ReadRaw()
	if err == nil && s.loaded && s.err == nil && (raw == nil) == (s.raw == nil) && bytes.Equal(raw, s.raw) {
		s.stamp = stamp
		return nil
	}
	var cfg *core.Config
	if err == nil {
		cfg, err = config.Decode(raw)
	}
	if err != nil {
		s.err = err
		if s.cfg == nil {
			def := core.DefaultConfig()
			s.cfg = &def
		}
		return err
	}
	s.cfg, s.raw, s.stamp, s.err, s.loaded = cfg, raw, stamp, nil, true
	return nil
}

func cloneConfig(cfg *core.Config) *core.Config {
	data, _ := json.Marshal(cfg)
	var out core.Config
	_ = json.Unmarshal(data, &out)
	out.Normalize()
	return &out
}

func (s *Service) snapshot() (*core.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.syncLocked(false)
	return cloneConfig(s.cfg), s.err
}

// Config returns a private copy of the current configuration.
func (s *Service) Config() *core.Config {
	cfg, _ := s.snapshot()
	return cfg
}

// runtimeConfig is Config for paths that generate or apply a runtime; it
// refuses to proceed from a fallback snapshot when config.json is unreadable.
func (s *Service) runtimeConfig() (*core.Config, error) {
	cfg, err := s.snapshot()
	if err != nil {
		return nil, fmt.Errorf("配置文件不可读，已拒绝生成运行配置：%w", err)
	}
	return cfg, nil
}

// update is the only write path for config.json. mutate receives a private
// copy of the freshly read configuration; returning an error aborts the
// transaction and leaves both disk and memory unchanged. mutate must not call
// other Service methods that take s.mu.
func (s *Service) update(mutate func(cfg *core.Config) error) error {
	unlock, err := s.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.syncLocked(true); err != nil {
		return &Error{Code: CodePrecondition, Message: "配置文件不可读，已拒绝写入以免覆盖：" + err.Error()}
	}
	next := cloneConfig(s.cfg)
	if err := mutate(next); err != nil {
		return err
	}
	data, err := config.Encode(next)
	if err != nil {
		return err
	}
	if err := s.Store.WriteConfig(data); err != nil {
		return err
	}
	saved, err := config.Decode(data)
	if err != nil {
		return err
	}
	s.cfg, s.raw, s.stamp, s.err, s.loaded = saved, data, s.statConfig(), nil, true
	return nil
}

func (s *Service) Status() ServiceStatus {
	cfg, loadErr := s.snapshot()
	bridge := cfg.Bridge
	if loadErr == nil {
		// Expose the policies the runtime actually uses: an entry saved
		// without Mode falls back to the defaults for that network mode.
		bridge.Policies = make(map[core.NetworkMode]core.BridgePolicy, len(cfg.Bridge.Policies))
		for policyMode, policy := range cfg.Bridge.Policies {
			if policy.Mode == "" {
				policy = core.DefaultBridgeConfig().Policies[policyMode]
			}
			bridge.Policies[policyMode] = policy
		}
	}
	engine := "embedded sing-box"
	version := "sing-box " + dataplane.EmbeddedVersion
	networkState, networkErr := s.readNetworkState()
	mode := core.NetworkOffice
	if networkErr == nil {
		mode = effectiveMode(networkState.Mode)
	}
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
	upstream := cfg.Upstream
	if upstream.Password != "" {
		upstream.Password = core.MaskedSecret
	}
	policy := bridge.Policy(mode)
	upstreamInUse := core.UpstreamInUse(cfg.Upstream, policy)
	status := ServiceStatus{
		Version: appversion.Version, Build: appversion.BuildNumber(),
		Platform: platform.Label(), Engine: engine, EngineVersion: version,
		Node: cfg.Node.View(), Nodes: cfg.NodeViews(), NodeConfigured: cfg.Node.Server != "",
		Upstream: upstream, UpstreamInUse: upstreamInUse, Split: cfg.Split, Bridge: bridge,
		NetworkMode: mode, DNS: cfg.DNS, LANGateway: lanStatus, LANGatewayConfig: cfg.LANGateway,
		Sources:     cfg.Sources,
		Services:    services,
		RuntimePath: s.Store.Paths.Runtime("config.json"),
		ConfigPath:  s.Store.Paths.ConfigFile(),
		LastError:   errorString(loadErr),
	}
	status.Node.Active = cfg.Node.Server != ""
	if loadErr == nil {
		status.Revisions = s.revisions(cfg, editSections, editProjection)
	}
	deployed := s.deployState(cfg, mode)
	status.Pending, status.AppliedAt, status.RunningMode, status.DeployWarning = deployed.Pending, deployed.AppliedAt, deployed.RunningMode, deployed.Warning
	if networkErr == nil {
		status.Network = networkState
		status.NetworkPinned = networkState.Pinned
	}
	status.Normalize()
	return status
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// prepareNode trims and defaults identity fields and checks the endpoint.
func prepareNode(node core.Node) (core.Node, error) {
	node.Name = strings.TrimSpace(node.Name)
	node.Server = strings.TrimSpace(node.Server)
	node.Protocol = strings.ToLower(strings.TrimSpace(node.Protocol))
	if node.Protocol == "" {
		node.Protocol = "trojan"
	}
	if node.Name == "" {
		node.Name = fmt.Sprintf("%s:%d", node.Server, node.Port)
	}
	if node.Server == "" || node.Port < 1 || node.Port > 65535 {
		return node, fmt.Errorf("节点 %q 的服务器或端口无效（端口 1-65535）", node.Name)
	}
	if !core.ValidHost(node.Server) {
		return node, fmt.Errorf("节点 %q 的服务器地址无效: %q", node.Name, node.Server)
	}
	if !core.SupportedProtocol(node.Protocol) {
		return node, fmt.Errorf("节点 %q 的协议不受支持: %s", node.Name, node.Protocol)
	}
	return node, nil
}

// upsertNode replaces the library entry with the same key or appends it. It
// reports whether an existing entry was replaced.
func upsertNode(cfg *core.Config, node core.Node) bool {
	key := node.Key()
	for index := range cfg.Nodes {
		if cfg.Nodes[index].Key() == key {
			cfg.Nodes[index] = node
			return true
		}
	}
	cfg.Nodes = append(cfg.Nodes, node)
	return false
}

func (s *Service) ImportNode(raw string) (core.NodeView, error) {
	result, err := core.ParseNodeURL(raw)
	if err != nil {
		return core.NodeView{}, invalid(err)
	}
	node, err := prepareNode(result.Node)
	if err != nil {
		return core.NodeView{}, invalid(err)
	}
	if err := core.ValidateNodeCredentials(node); err != nil {
		return core.NodeView{}, invalid(err)
	}
	if err := s.update(func(cfg *core.Config) error {
		cfg.Node = node
		upsertNode(cfg, node)
		return nil
	}); err != nil {
		return core.NodeView{}, err
	}
	view := node.View()
	view.Active = true
	return view, nil
}

// Nodes returns every saved node, masked for display.
func (s *Service) Nodes() []core.NodeView {
	return s.Config().NodeViews()
}

// ActivateNode makes a saved node the active outbound.
func (s *Service) ActivateNode(name string) (core.NodeView, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return core.NodeView{}, &Error{Code: CodeInvalid, Field: "name", Message: "节点名称不能为空"}
	}
	var view core.NodeView
	err := s.update(func(cfg *core.Config) error {
		for _, node := range cfg.Nodes {
			if node.Name == name || node.Key() == name {
				cfg.Node = node
				view = node.View()
				view.Active = true
				return nil
			}
		}
		return &Error{Code: CodeNotFound, Field: "name", Message: "未找到节点: " + name}
	})
	return view, err
}

// DeleteNode removes a saved node. The active node cannot be deleted; switch
// to another node first.
func (s *Service) DeleteNode(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return &Error{Code: CodeInvalid, Field: "name", Message: "节点名称不能为空"}
	}
	return s.update(func(cfg *core.Config) error {
		for index, node := range cfg.Nodes {
			if node.Name != name && node.Key() != name {
				continue
			}
			if node.Key() == cfg.Node.Key() {
				return &Error{Code: CodeInvalid, Field: "name", Message: "「" + name + "」是当前使用的节点，无法删除；请先切换到其他节点"}
			}
			cfg.Nodes = append(cfg.Nodes[:index], cfg.Nodes[index+1:]...)
			return nil
		}
		return &Error{Code: CodeNotFound, Field: "name", Message: "未找到节点: " + name}
	})
}

// ImportNodes merges a batch of nodes into the saved library. The batch is
// all-or-nothing: any invalid node aborts the import without writing.
func (s *Service) ImportNodes(nodes []core.Node) (int, error) {
	prepared := make([]core.Node, 0, len(nodes))
	for _, raw := range nodes {
		node, err := prepareNode(raw)
		if err != nil {
			return 0, invalid(err)
		}
		if err := core.ValidateNodeCredentials(node); err != nil {
			return 0, invalid(fmt.Errorf("节点 %q: %w", node.Name, err))
		}
		prepared = append(prepared, node)
	}
	added := 0
	err := s.update(func(cfg *core.Config) error {
		added = 0
		activeKey := ""
		if cfg.Node.Server != "" {
			activeKey = cfg.Node.Key()
		}
		for _, node := range prepared {
			if !upsertNode(cfg, node) {
				added++
			}
			if activeKey != "" && node.Key() == activeKey {
				cfg.Node = node
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return added, nil
}

var errCredentialsRequired = fmt.Errorf("更换服务器或协议时需要重新输入凭据")

func nodeProtocol(node core.Node) string {
	if node.Protocol == "" {
		return "trojan"
	}
	return strings.ToLower(node.Protocol)
}

// resolveNodeSecrets turns blank or masked secrets into the stored values of
// the same library entry. Stored secrets are never carried to a different
// server or protocol, so credentials cannot leak to another endpoint.
func resolveNodeSecrets(node *core.Node, original *core.Node) error {
	same := original != nil && nodeProtocol(*original) == node.Protocol && strings.EqualFold(original.Server, node.Server)
	usesUUID := node.Protocol == "vless" || node.Protocol == "vmess" || node.Protocol == "tuic"
	usesPassword := node.Protocol != "vless" && node.Protocol != "vmess"
	stored := core.Node{}
	if original != nil {
		stored = *original
	}
	fields := []struct {
		value  *string
		stored string
		used   bool
	}{
		{&node.Password, stored.Password, usesPassword},
		{&node.UUID, stored.UUID, usesUUID},
		{&node.ObfsPassword, stored.ObfsPassword, node.Obfs != ""},
	}
	for _, field := range fields {
		if *field.value != "" && *field.value != core.MaskedSecret {
			continue
		}
		if field.stored == "" || !field.used {
			*field.value = ""
			continue
		}
		if !same {
			return errCredentialsRequired
		}
		*field.value = field.stored
	}
	return nil
}

// SaveNode saves the node and makes it active. The library key is the node
// name: a new name saves a new node (credentials required), never a rename.
// Blank or "***" secrets keep the stored value of the same node; empty
// Method/Flow and other plain fields are saved as given.
func (s *Service) SaveNode(input core.Node) (core.NodeView, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Server = strings.TrimSpace(input.Server)
	input.Protocol = strings.ToLower(strings.TrimSpace(input.Protocol))
	if input.Name == "" && input.Server != "" {
		input.Name = fmt.Sprintf("%s:%d", input.Server, input.Port)
	}
	var view core.NodeView
	err := s.update(func(cfg *core.Config) error {
		node := input
		var original *core.Node
		for index := range cfg.Nodes {
			if cfg.Nodes[index].Key() == node.Key() {
				found := cfg.Nodes[index]
				original = &found
				break
			}
		}
		if node.Protocol == "" && original != nil {
			node.Protocol = nodeProtocol(*original)
		}
		node, err := prepareNode(node)
		if err != nil {
			return invalid(err)
		}
		if err := resolveNodeSecrets(&node, original); err != nil {
			return invalid(err)
		}
		if err := core.ValidateNodeCredentials(node); err != nil {
			return invalid(err)
		}
		cfg.Node = node
		upsertNode(cfg, node)
		view = node.View()
		view.Active = true
		return nil
	})
	return view, err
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

// SaveLANGateway validates and saves the LAN gateway configuration. Disabling
// also removes the installed rules right away (fail-open).
func (s *Service) SaveLANGateway(gateway core.LANGatewayConfig) error {
	return s.saveLANGateway(gateway, "")
}

func (s *Service) saveLANGateway(gateway core.LANGatewayConfig, rev string) error {
	if err := s.update(func(cfg *core.Config) error {
		if err := s.checkRevision(cfg, "lan", rev); err != nil {
			return err
		}
		if err := langateway.Validate(gateway, cfg.DNS); err != nil {
			return invalid(err)
		}
		cfg.LANGateway = gateway
		return nil
	}); err != nil {
		return err
	}
	if !gateway.Enabled {
		s.opMu.Lock()
		defer s.opMu.Unlock()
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
	s.opMu.Lock()
	defer s.opMu.Unlock()
	cfg := s.Config()
	return langateway.Cleanup(cfg.LANGateway)
}

// SaveUpstream saves the corporate upstream. A password of "***" (the masked
// value returned by Status) keeps the stored password only while type, host
// and port are unchanged, so it can never be sent to a different proxy; ""
// clears it.
func (s *Service) SaveUpstream(up core.Upstream) error { return s.saveUpstream(up, "") }

func (s *Service) saveUpstream(up core.Upstream, rev string) error {
	up.Host = strings.TrimSpace(up.Host)
	up.Type = strings.ToLower(strings.TrimSpace(up.Type))
	return s.update(func(cfg *core.Config) error {
		if err := s.checkRevision(cfg, "upstream", rev); err != nil {
			return err
		}
		if up.Password == core.MaskedSecret {
			old := cfg.Upstream
			if old.Password != "" && (!strings.EqualFold(old.Host, up.Host) || old.Port != up.Port || !strings.EqualFold(old.Type, up.Type)) {
				return &Error{Code: CodeInvalid, Field: "password", Message: "更换上游代理的地址、端口或类型时需要重新输入密码"}
			}
			up.Password = old.Password
		}
		probe := core.Config{Upstream: up}
		probe.Normalize()
		if err := core.ValidateUpstream(probe.Upstream); err != nil {
			return invalid(err)
		}
		cfg.Upstream = probe.Upstream
		return nil
	})
}

func (s *Service) SaveSplit(split core.SplitConfig) error { return s.saveSplit(split, "") }

func (s *Service) saveSplit(split core.SplitConfig, rev string) error {
	if err := core.ValidateSplit(split); err != nil {
		return invalid(err)
	}
	return s.update(func(cfg *core.Config) error {
		if err := s.checkRevision(cfg, "split", rev); err != nil {
			return err
		}
		cfg.Split = split
		return nil
	})
}

func (s *Service) SaveBridge(bridge core.BridgeConfig) error { return s.saveBridge(bridge, "") }

func (s *Service) saveBridge(bridge core.BridgeConfig, rev string) error {
	if err := core.ValidateBridge(bridge); err != nil {
		return invalid(err)
	}
	return s.update(func(cfg *core.Config) error {
		if err := s.checkRevision(cfg, "bridge", rev); err != nil {
			return err
		}
		cfg.Bridge = bridge
		return nil
	})
}

func (s *Service) SaveDNS(dns core.DNSConfig) error { return s.saveDNS(dns, "") }

func (s *Service) saveDNS(dns core.DNSConfig, rev string) error {
	probe := core.Config{DNS: dns}
	probe.Normalize()
	if err := core.ValidateDNS(probe.DNS); err != nil {
		return invalid(err)
	}
	return s.update(func(cfg *core.Config) error {
		if err := s.checkRevision(cfg, "dns", rev); err != nil {
			return err
		}
		cfg.DNS = probe.DNS
		return nil
	})
}

func (s *Service) SaveSources(sources core.SourceConfig) error { return s.saveSources(sources, "") }

func (s *Service) saveSources(sources core.SourceConfig, rev string) error {
	if err := core.ValidateSources(sources); err != nil {
		return invalid(err)
	}
	return s.update(func(cfg *core.Config) error {
		if err := s.checkRevision(cfg, "sources", rev); err != nil {
			return err
		}
		cfg.Sources = keepSourceResults(sources, cfg.Sources)
		return nil
	})
}

// SetSplitMode changes only the split mode, so a quick mode switch never
// writes back a stale copy of the rule lists.
func (s *Service) SetSplitMode(mode core.SplitMode) error {
	if !mode.Valid() {
		return &Error{Code: CodeInvalid, Field: "mode", Message: fmt.Sprintf("分流模式无效: %q", mode)}
	}
	return s.update(func(cfg *core.Config) error {
		cfg.Split.Mode = mode
		return nil
	})
}

// keepSourceResults takes the download results of each source from the
// stored config, because an editor may have been opened before a refresh
// finished and its copy of them is stale. A new source or one whose URL
// changed starts without results.
func keepSourceResults(next, stored core.SourceConfig) core.SourceConfig {
	type key struct {
		category  core.SourceCategory
		name, url string
	}
	results := map[key]core.Source{}
	for _, source := range stored.Sources {
		results[key{source.Category, source.Name, source.URL}] = source
	}
	out := next
	out.Sources = make([]core.Source, len(next.Sources))
	for index, source := range next.Sources {
		old := results[key{source.Category, source.Name, source.URL}]
		source.Count, source.Size = old.Count, old.Size
		source.Status, source.Error, source.UpdatedAt = old.Status, old.Error, old.UpdatedAt
		out.Sources[index] = source
	}
	return out
}

// SaveSection replaces one config section from JSON. rev is the section
// revision from Status; a stale rev fails with CodeConflict instead of
// overwriting another editor's change ("" skips the check). Masked secrets
// ("***") keep their stored values under the same rules as the typed saves.
func (s *Service) SaveSection(section string, data json.RawMessage, rev string) error {
	decode := func(target any) error {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(target); err != nil {
			return &Error{Code: CodeInvalid, Field: section, Message: "配置格式无效：" + err.Error()}
		}
		return nil
	}
	switch section {
	case "upstream":
		var value core.Upstream
		if err := decode(&value); err != nil {
			return err
		}
		return s.saveUpstream(value, rev)
	case "split":
		var value core.SplitConfig
		if err := decode(&value); err != nil {
			return err
		}
		return s.saveSplit(value, rev)
	case "bridge":
		var value core.BridgeConfig
		if err := decode(&value); err != nil {
			return err
		}
		return s.saveBridge(value, rev)
	case "dns":
		var value core.DNSConfig
		if err := decode(&value); err != nil {
			return err
		}
		return s.saveDNS(value, rev)
	case "lan":
		var value core.LANGatewayConfig
		if err := decode(&value); err != nil {
			return err
		}
		return s.saveLANGateway(value, rev)
	case "sources":
		var value core.SourceConfig
		if err := decode(&value); err != nil {
			return err
		}
		return s.saveSources(value, rev)
	}
	return &Error{Code: CodeInvalid, Field: "section", Message: "未知配置分区: " + section}
}

// Section returns one config section for editing, with secrets masked, and
// its revision for SaveSection.
func (s *Service) Section(section string) (any, string, error) {
	cfg, err := s.snapshot()
	if err != nil {
		return nil, "", &Error{Code: CodePrecondition, Message: "配置文件不可读：" + err.Error()}
	}
	var value any
	switch section {
	case "upstream":
		up := cfg.Upstream
		if up.Password != "" {
			up.Password = core.MaskedSecret
		}
		value = up
	case "split":
		value = cfg.Split
	case "bridge":
		value = cfg.Bridge
	case "dns":
		value = cfg.DNS
	case "lan":
		value = cfg.LANGateway
	case "sources":
		value = cfg.Sources
	default:
		return nil, "", &Error{Code: CodeInvalid, Field: "section", Message: "未知配置分区: " + section + "（可用：" + strings.Join(editSections, "、") + "）"}
	}
	return value, s.revisions(cfg, []string{section}, editProjection)[section], nil
}

// TrustNetwork records the fingerprint of the current network (written by
// DetectNetwork) as trusted for mode.
func (s *Service) TrustNetwork(mode core.NetworkMode) error {
	if !mode.Valid() {
		return fmt.Errorf("网络模式无效: %q", mode)
	}
	state, err := s.readNetworkState()
	if err != nil || strings.TrimSpace(state.Fingerprint) == "" {
		return fmt.Errorf("当前网络指纹未知，请先重新探测网络")
	}
	fingerprint := strings.TrimSpace(state.Fingerprint)
	return s.update(func(cfg *core.Config) error {
		if cfg.Bridge.Trusted == nil {
			cfg.Bridge.Trusted = map[core.NetworkMode][]string{}
		}
		for _, existing := range cfg.Bridge.Trusted[mode] {
			if existing == fingerprint {
				return nil
			}
		}
		cfg.Bridge.Trusted[mode] = append(cfg.Bridge.Trusted[mode], fingerprint)
		return nil
	})
}

func (s *Service) runtimeOptions(mode core.NetworkMode) core.RuntimeOptions {
	return core.RuntimeOptions{StateDir: s.Store.Paths.StateDir, NetworkMode: mode}
}

// buildRuntimeData renders the runtime config for the current network mode.
func (s *Service) buildRuntimeData() ([]byte, error) {
	cfg, err := s.runtimeConfig()
	if err != nil {
		return nil, err
	}
	data, err := core.MarshalRuntimeConfig(cfg, s.runtimeOptions(s.NetworkMode()))
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// checkRuntimeData constructs (but never starts) the embedded engine from a
// temporary copy, so a broken config is caught before anything is replaced
// or restarted.
func checkRuntimeData(data []byte) error {
	dir, err := os.MkdirTemp("", "causeway-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "config.json")
	if err := config.AtomicWrite(path, data, 0o600); err != nil {
		return err
	}
	return dataplane.Check(path)
}

func (s *Service) TestNode() (CheckResult, error) {
	data, err := s.buildRuntimeData()
	if err != nil {
		return CheckResult{}, err
	}
	if err := checkRuntimeData(data); err != nil {
		return CheckResult{OK: false, Engine: "embedded sing-box " + dataplane.EmbeddedVersion, Output: err.Error()}, nil
	}
	return CheckResult{OK: true, Engine: "embedded sing-box " + dataplane.EmbeddedVersion, Output: "引擎构建检查通过（未建立真实连接）"}, nil
}

type ApplyResult struct {
	OK          bool     `json:"ok"`
	ConfigPath  string   `json:"config_path"`
	RuntimePath string   `json:"runtime_path"`
	Message     string   `json:"message"`
	Warnings    []string `json:"warnings,omitempty"`
}

// Apply checks the new runtime first; only a config that the engine accepts
// replaces the runtime file and restarts the data plane. A failed restart is
// reported but not rolled back automatically. Apply is serialized with every
// other deploy (restart, stop, network switch) across processes.
func (s *Service) Apply() (ApplyResult, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	result := ApplyResult{ConfigPath: s.Store.Paths.ConfigFile(), RuntimePath: s.Store.Paths.Runtime("config.json")}
	unlock, err := s.deployLock(true)
	if err != nil {
		result.Message = err.Error()
		return result, err
	}
	defer unlock()
	if _, err := s.publishRuntime(false); err != nil {
		result.Message = err.Error()
		return result, err
	}
	if s.Config().DNS.Enabled {
		if _, err := s.EnsureDNSBackup(); err != nil {
			result.Warnings = append(result.Warnings, "系统 DNS 备份失败，恢复 DNS 可能不可用："+err.Error())
		}
	}
	snapshot, err := s.Store.Backup("apply")
	if err != nil {
		result.Warnings = append(result.Warnings, "配置快照失败："+err.Error())
	}
	if err := s.restartDataPlane(); err != nil {
		result.Message = "运行配置已写入，但数据面重启失败：" + err.Error()
		return result, fmt.Errorf("%s", result.Message)
	}
	result.OK = true
	result.Message = "预检通过，运行配置已更新，数据面已重启"
	if snapshot != "" {
		result.Message += "；本次配置快照 " + filepath.Base(snapshot)
	}
	for _, warning := range result.Warnings {
		result.Message += "\n⚠ " + warning
	}
	return result, nil
}

// RestartService restarts a service after the same engine preflight as Apply.
func (s *Service) RestartService(name string) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	switch name {
	case "", "causeway.service":
		unlock, err := s.deployLock(true)
		if err != nil {
			return err
		}
		defer unlock()
		if _, err := s.publishRuntime(false); err != nil {
			return err
		}
		return s.restartDataPlane()
	case "causewayd.service":
		return s.restartDaemon()
	default:
		return &Error{Code: CodeInvalid, Field: "name", Message: "未知服务: " + name}
	}
}

const (
	maxLogLines = 2000
	maxLogBytes = 512 << 10
)

// Logs returns the newest data plane log lines, capped in lines and bytes.
func (s *Service) Logs(lines int) (string, error) {
	lines = min(max(lines, 1), maxLogLines)
	text, err := s.dataPlaneLogs(lines)
	if len(text) > maxLogBytes {
		text = text[len(text)-maxLogBytes:]
		if cut := strings.IndexByte(text, '\n'); cut >= 0 {
			text = text[cut+1:]
		}
	}
	return text, err
}

func (s *Service) StopService() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	unlock, err := s.deployLock(true)
	if err != nil {
		return err
	}
	defer unlock()
	return s.stopServices()
}

func (s *Service) RefreshSources() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return s.UpdateSources(ctx)
}

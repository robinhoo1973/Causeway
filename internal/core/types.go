package core

import (
	"fmt"
	"reflect"
	"strings"
	"time"
)

const Version = 1

type Action string

const (
	ActionProxy  Action = "proxy"
	ActionDirect Action = "direct"
	ActionBlock  Action = "block"
)

func (a Action) Valid() bool {
	switch a {
	case ActionProxy, ActionDirect, ActionBlock:
		return true
	default:
		return false
	}
}

type SplitMode string

const (
	ModeSmart    SplitMode = "smart"
	ModeOverseas SplitMode = "overseas"
	ModeTravel   SplitMode = "travel"
	ModeGlobal   SplitMode = "global"
	ModeDirect   SplitMode = "direct"
)

var SplitModes = []SplitMode{ModeSmart, ModeOverseas, ModeTravel, ModeGlobal, ModeDirect}

func (m SplitMode) Valid() bool {
	switch m {
	case ModeSmart, ModeOverseas, ModeTravel, ModeGlobal, ModeDirect:
		return true
	default:
		return false
	}
}

func (m SplitMode) Label() string {
	switch m {
	case ModeSmart:
		return "智能分流"
	case ModeOverseas:
		return "代理境外"
	case ModeTravel:
		return "海外旅行"
	case ModeGlobal:
		return "全局代理"
	case ModeDirect:
		return "流量直连"
	default:
		return string(m)
	}
}

type NetworkMode string

const (
	NetworkOffice  NetworkMode = "office"
	NetworkHome    NetworkMode = "home"
	NetworkHotel   NetworkMode = "hotel"
	NetworkUnknown NetworkMode = "unknown"
)

var NetworkModes = []NetworkMode{NetworkOffice, NetworkHome, NetworkHotel, NetworkUnknown}

func (m NetworkMode) Valid() bool {
	switch m {
	case NetworkOffice, NetworkHome, NetworkHotel, NetworkUnknown:
		return true
	default:
		return false
	}
}

func (m NetworkMode) Label() string {
	switch m {
	case NetworkOffice:
		return "公司网络"
	case NetworkHome:
		return "家庭网络"
	case NetworkHotel:
		return "酒店旅馆"
	case NetworkUnknown:
		return "未知网络"
	default:
		return string(m)
	}
}

type ExitPolicy string

const (
	ExitCompany ExitPolicy = "company"
	ExitDirect  ExitPolicy = "direct"
	ExitBlock   ExitPolicy = "block"
)

func (e ExitPolicy) Valid() bool {
	return e == ExitCompany || e == ExitDirect || e == ExitBlock
}

type DNSMode string

const (
	DNSCompany   DNSMode = "company"
	DNSDomestic  DNSMode = "domestic"
	DNSRemote    DNSMode = "remote"
	DNSBlock     DNSMode = "block"
	DNSPortal    DNSMode = "portal"
	DNSDHCP      DNSMode = "dhcp"
	DNSUnchanged DNSMode = "unchanged"
)

type Transport struct {
	Type        string `json:"type,omitempty"`
	Path        string `json:"path,omitempty"`
	Host        string `json:"host,omitempty"`
	ServiceName string `json:"service_name,omitempty"`
	EarlyData   int    `json:"early_data,omitempty"`
	EarlyHeader string `json:"early_header,omitempty"`
}

type TLS struct {
	// Mode is "" for the protocol default (the behaviour before this field
	// existed), "tls" to force TLS on, or "none" for an explicitly plaintext
	// link. Protocols that require TLS reject "none".
	Mode        string   `json:"mode,omitempty"`
	ServerName  string   `json:"server_name,omitempty"`
	ALPN        []string `json:"alpn,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	Insecure    bool     `json:"insecure,omitempty"`
	Reality     bool     `json:"reality,omitempty"`
	PublicKey   string   `json:"public_key,omitempty"`
	ShortID     string   `json:"short_id,omitempty"`
}

type Node struct {
	Protocol     string    `json:"protocol,omitempty"`
	Name         string    `json:"name,omitempty"`
	Server       string    `json:"server"`
	Port         int       `json:"port"`
	Password     string    `json:"password,omitempty"`
	UUID         string    `json:"uuid,omitempty"`
	Method       string    `json:"method,omitempty"`
	Flow         string    `json:"flow,omitempty"`
	Security     string    `json:"security,omitempty"`
	AlterID      int       `json:"alter_id,omitempty"`
	Plugin       string    `json:"plugin,omitempty"`
	PluginOpts   string    `json:"plugin_opts,omitempty"`
	Obfs         string    `json:"obfs,omitempty"`
	ObfsPassword string    `json:"obfs_password,omitempty"`
	Congestion   string    `json:"congestion,omitempty"`
	Username     string    `json:"username,omitempty"`
	Transport    Transport `json:"transport,omitempty"`
	TLS          TLS       `json:"tls,omitempty"`
}

// NodeView is the display form of a Node. Secrets (Password, UUID,
// ObfsPassword) are masked as "***"; every other field is carried so that
// editors can round-trip a node without losing settings they do not show.
type NodeView struct {
	Protocol     string    `json:"protocol,omitempty"`
	Name         string    `json:"name,omitempty"`
	Server       string    `json:"server"`
	Port         int       `json:"port"`
	Transport    Transport `json:"transport,omitempty"`
	TLS          TLS       `json:"tls,omitempty"`
	Method       string    `json:"method,omitempty"`
	Flow         string    `json:"flow,omitempty"`
	Security     string    `json:"security,omitempty"`
	AlterID      int       `json:"alter_id,omitempty"`
	Plugin       string    `json:"plugin,omitempty"`
	PluginOpts   string    `json:"plugin_opts,omitempty"`
	Obfs         string    `json:"obfs,omitempty"`
	ObfsPassword string    `json:"obfs_password,omitempty"`
	Congestion   string    `json:"congestion,omitempty"`
	Username     string    `json:"username,omitempty"`
	UUID         string    `json:"uuid,omitempty"`
	Password     string    `json:"password"`
	Active       bool      `json:"active,omitempty"`
}

// MaskedSecret is the placeholder used for secrets in views. Save paths treat
// it as "keep the stored value".
const MaskedSecret = "***"

func maskSecret(value string) string {
	if value == "" {
		return ""
	}
	return MaskedSecret
}

// Key returns the stable library identity for a node.
func (n Node) Key() string {
	if strings.TrimSpace(n.Name) != "" {
		return "name:" + n.Name
	}
	return fmt.Sprintf("%s:%s:%d", n.Protocol, n.Server, n.Port)
}

// Views returns masked views of the saved nodes, marking the active one.
func (c *Config) NodeViews() []NodeView {
	active := c.Node.Key()
	views := make([]NodeView, 0, len(c.Nodes))
	for _, node := range c.Nodes {
		view := node.View()
		view.Active = node.Key() == active
		views = append(views, view)
	}
	return views
}

func (n Node) View() NodeView {
	protocol := n.Protocol
	if protocol == "" {
		protocol = "trojan"
	}
	return NodeView{
		Protocol: protocol, Name: n.Name, Server: n.Server, Port: n.Port,
		Transport: n.Transport, TLS: n.TLS, Method: n.Method, Flow: n.Flow,
		Security: n.Security, AlterID: n.AlterID, Plugin: n.Plugin, PluginOpts: n.PluginOpts,
		Obfs: n.Obfs, ObfsPassword: maskSecret(n.ObfsPassword), Congestion: n.Congestion,
		Username: n.Username, UUID: maskSecret(n.UUID), Password: maskSecret(n.Password),
	}
}

// Node converts a view back into an editable node. Masked secrets stay
// masked; the service resolves them against the stored node.
func (v NodeView) Node() Node {
	return Node{
		Protocol: v.Protocol, Name: v.Name, Server: v.Server, Port: v.Port,
		Password: v.Password, UUID: v.UUID, Method: v.Method, Flow: v.Flow,
		Security: v.Security, AlterID: v.AlterID, Plugin: v.Plugin, PluginOpts: v.PluginOpts,
		Obfs: v.Obfs, ObfsPassword: v.ObfsPassword, Congestion: v.Congestion,
		Username: v.Username, Transport: v.Transport, TLS: v.TLS,
	}
}

type Upstream struct {
	Mode            string `json:"mode"` // auto | always | direct
	Type            string `json:"type"` // http | socks5
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	ProbeURL        string `json:"probe_url,omitempty"`
	TimeoutSeconds  int    `json:"timeout_seconds,omitempty"`
	IntervalSeconds int    `json:"interval_seconds,omitempty"`
}

// Configured reports whether the upstream has a usable host and port.
func (u Upstream) Configured() bool {
	return u.Host != "" && u.Port > 0
}

func DefaultUpstream() Upstream {
	return Upstream{Mode: "auto", Type: "http", TimeoutSeconds: 3, IntervalSeconds: 90}
}

type BridgePolicy struct {
	Mode                 NetworkMode `json:"mode"`
	Exit                 ExitPolicy  `json:"exit"`
	DNS                  DNSMode     `json:"dns"`
	Unmatched            ExitPolicy  `json:"unmatched"`
	Portal               bool        `json:"portal"`
	PortalDomains        []string    `json:"portal_domains,omitempty"`
	PauseDNSBeforeAuth   bool        `json:"pause_dns_before_auth,omitempty"`
	BlockCompanyFallback bool        `json:"block_company_fallback,omitempty"`
	AutoTrust            bool        `json:"auto_trust,omitempty"`
	AllowOverride        bool        `json:"allow_override,omitempty"`
	Fallback             ExitPolicy  `json:"fallback,omitempty"`
}

type BridgeConfig struct {
	Policies map[NetworkMode]BridgePolicy `json:"policies"`
	Trusted  map[NetworkMode][]string     `json:"trusted,omitempty"`
}

// Policy returns the stored policy for a mode, falling back to the default
// when the mode key is absent or its Mode field is empty.
func (b BridgeConfig) Policy(mode NetworkMode) BridgePolicy {
	policy := b.Policies[mode]
	if policy.Mode == "" {
		policy = DefaultBridgeConfig().Policies[mode]
	}
	return policy
}

func DefaultBridgeConfig() BridgeConfig {
	return BridgeConfig{
		Policies: map[NetworkMode]BridgePolicy{
			NetworkOffice: {
				Mode: NetworkOffice, Exit: ExitCompany, DNS: DNSCompany,
				Unmatched: ExitCompany, Fallback: ExitBlock,
			},
			NetworkHome: {
				Mode: NetworkHome, Exit: ExitDirect, DNS: DNSDomestic,
				Unmatched: ExitDirect, AutoTrust: true, Fallback: ExitBlock,
			},
			NetworkHotel: {
				Mode: NetworkHotel, Exit: ExitDirect, DNS: DNSPortal,
				Unmatched: ExitDirect, Portal: true,
				PortalDomains:      []string{".hotel", ".gateway", ".local", "captive.apple.com"},
				PauseDNSBeforeAuth: true, BlockCompanyFallback: true, Fallback: ExitBlock,
			},
			NetworkUnknown: {
				Mode: NetworkUnknown, Exit: ExitBlock, DNS: DNSBlock,
				Unmatched: ExitBlock, AllowOverride: true, Fallback: ExitBlock,
			},
		},
		Trusted: map[NetworkMode][]string{},
	}
}

type UserPolicy struct {
	Domains  map[Action][]string `json:"domains,omitempty"`
	IPs      map[Action][]string `json:"ips,omitempty"`
	RuleSets map[Action][]string `json:"rule_sets,omitempty"`
}

func (p UserPolicy) Values(action Action) (domains, ips, ruleSets []string) {
	return p.Domains[action], p.IPs[action], p.RuleSets[action]
}

func (p UserPolicy) Count(action Action) int {
	return len(p.Domains[action]) + len(p.IPs[action]) + len(p.RuleSets[action])
}

type SplitConfig struct {
	Mode    SplitMode  `json:"mode"`
	Policy  UserPolicy `json:"policy"`
	Adblock bool       `json:"adblock"`
}

func DefaultSplitConfig() SplitConfig {
	return SplitConfig{
		Mode: ModeSmart,
		Policy: UserPolicy{
			Domains:  map[Action][]string{},
			IPs:      map[Action][]string{},
			RuleSets: map[Action][]string{},
		},
		Adblock: true,
	}
}

type SourceCategory string

const (
	SourceChnroute  SourceCategory = "chnroute"
	SourceChnroute6 SourceCategory = "chnroute6"
	SourceChnlist   SourceCategory = "chnlist"
	SourceGfwlist   SourceCategory = "gfwlist"
	SourceGeoIP     SourceCategory = "geoip"
	SourceGeoSite   SourceCategory = "geosite"
	SourceAdlist    SourceCategory = "adlist"
)

type Source struct {
	Category  SourceCategory `json:"category"`
	Name      string         `json:"name"`
	URL       string         `json:"url"`
	Enabled   bool           `json:"enabled"`
	Format    string         `json:"format,omitempty"`
	Count     int64          `json:"count,omitempty"`
	Size      int64          `json:"size,omitempty"`
	Status    string         `json:"status,omitempty"`
	Error     string         `json:"error,omitempty"`
	UpdatedAt time.Time      `json:"updated_at,omitempty"`
}

type SourceConfig struct {
	Sources    []Source `json:"sources"`
	UpdateDays []string `json:"update_days,omitempty"`
	UpdateTime string   `json:"update_time,omitempty"`
	Auto       bool     `json:"auto"`
}

type DNSUpstream struct {
	Tag       string `json:"tag"`
	Type      string `json:"type"`
	Address   string `json:"address"`
	Detour    string `json:"detour,omitempty"`
	Bootstrap string `json:"bootstrap,omitempty"`
	Enabled   bool   `json:"enabled"`
}

type DNSConfig struct {
	Enabled       bool          `json:"enabled"`
	Mode          string        `json:"mode"` // hijack | native | disabled
	TUNAddress    string        `json:"tun_address"`
	DNSAddress    string        `json:"dns_address"`
	Upstreams     []DNSUpstream `json:"upstreams"`
	Domestic      DNSUpstream   `json:"domestic"`
	Remote        DNSUpstream   `json:"remote"`
	Bootstrap     DNSUpstream   `json:"bootstrap"`
	Company       DNSUpstream   `json:"company"`
	Strategy      string        `json:"strategy"`
	IPv6          bool          `json:"ipv6"`
	FakeIP        bool          `json:"fakeip"`
	Cache         bool          `json:"cache"`
	FailClosed    bool          `json:"fail_closed"`
	BlockDoT      bool          `json:"block_dot"`
	BlockKnownDoH bool          `json:"block_known_doh"`
	PortalBypass  bool          `json:"portal_bypass"`
	StrictRoute   bool          `json:"strict_route"`
	// HijackAllPort53 sends every captured port-53 query to the Causeway DNS
	// router, including queries to hard-coded resolvers. Opt-in.
	HijackAllPort53 bool `json:"hijack_all_port53,omitempty"`
}

func DefaultDNSConfig() DNSConfig {
	return DNSConfig{
		Enabled: true, Mode: "hijack",
		TUNAddress: "172.19.0.1/30", DNSAddress: "172.19.0.2",
		Domestic:  DNSUpstream{Tag: "domestic", Type: "udp", Address: "223.5.5.5", Detour: "direct", Enabled: true},
		Remote:    DNSUpstream{Tag: "remote", Type: "https", Address: "https://1.1.1.1/dns-query", Detour: "proxy", Bootstrap: "223.5.5.5", Enabled: true},
		Bootstrap: DNSUpstream{Tag: "bootstrap", Type: "udp", Address: "223.5.5.5", Detour: "direct", Enabled: true},
		Company:   DNSUpstream{Tag: "company", Type: "udp", Address: "", Detour: "direct", Enabled: false},
		Strategy:  "prefer_ipv4", IPv6: true, Cache: true, FailClosed: true,
		BlockDoT: true, BlockKnownDoH: true, StrictRoute: true,
	}
}

type LANGatewayDNS struct {
	Mode     string `json:"mode"`
	Endpoint string `json:"endpoint"`
	Port     int    `json:"port"`
}

type LANGatewayConfig struct {
	Enabled        bool          `json:"enabled"`
	Interfaces     []string      `json:"interfaces"`
	CIDRs          []string      `json:"cidrs"`
	BypassCIDRs    []string      `json:"bypass_cidrs"`
	NAT            string        `json:"nat"` // external | auto | none
	DNS            LANGatewayDNS `json:"dns"`
	FailMode       string        `json:"fail_mode"` // open | closed
	IPv6           bool          `json:"ipv6"`
	AllowProxyPort bool          `json:"allow_proxy_port"`
}

func DefaultLANGatewayConfig(dns DNSConfig) LANGatewayConfig {
	endpoint := dns.DNSAddress
	if endpoint == "" {
		endpoint = "172.19.0.2"
	}
	return LANGatewayConfig{
		Interfaces: []string{"br-lan"},
		CIDRs:      []string{"192.168.50.0/24"},
		BypassCIDRs: []string{
			"192.168.0.0/16", "10.0.0.0/8", "172.16.0.0/12",
			"169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4",
		},
		NAT: "external", FailMode: "open",
		DNS: LANGatewayDNS{Mode: "external", Endpoint: endpoint, Port: 53},
	}
}

// UpstreamInUse reports whether the runtime will detour through the
// corporate HTTP/SOCKS upstream for the given bridge policy.
func UpstreamInUse(up Upstream, policy BridgePolicy) bool {
	return policy.Exit == ExitCompany && !strings.EqualFold(up.Mode, "direct") && up.Configured()
}

type Config struct {
	Version    int              `json:"version"`
	Node       Node             `json:"node"`
	Nodes      []Node           `json:"nodes,omitempty"`
	Upstream   Upstream         `json:"upstream"`
	Split      SplitConfig      `json:"split"`
	Bridge     BridgeConfig     `json:"bridge"`
	DNS        DNSConfig        `json:"dns"`
	LANGateway LANGatewayConfig `json:"lan_gateway"`
	Sources    SourceConfig     `json:"sources"`
}

func DefaultConfig() Config {
	return Config{
		Version:    Version,
		Upstream:   DefaultUpstream(),
		Split:      DefaultSplitConfig(),
		Bridge:     DefaultBridgeConfig(),
		DNS:        DefaultDNSConfig(),
		LANGateway: DefaultLANGatewayConfig(DefaultDNSConfig()),
		Sources:    DefaultSourceConfig(),
	}
}

func (c *Config) normalizeLANGateway() {
	defaults := DefaultLANGatewayConfig(c.DNS)
	if len(c.LANGateway.Interfaces) == 0 {
		c.LANGateway.Interfaces = defaults.Interfaces
	}
	if len(c.LANGateway.CIDRs) == 0 {
		c.LANGateway.CIDRs = defaults.CIDRs
	}
	if len(c.LANGateway.BypassCIDRs) == 0 {
		c.LANGateway.BypassCIDRs = defaults.BypassCIDRs
	}
	if c.LANGateway.NAT == "" {
		c.LANGateway.NAT = defaults.NAT
	}
	if c.LANGateway.FailMode == "" {
		c.LANGateway.FailMode = defaults.FailMode
	}
	if c.LANGateway.DNS.Mode == "" {
		c.LANGateway.DNS.Mode = defaults.DNS.Mode
	}
	if c.LANGateway.DNS.Port == 0 {
		c.LANGateway.DNS.Port = defaults.DNS.Port
	}
	if c.LANGateway.DNS.Endpoint == "" {
		c.LANGateway.DNS.Endpoint = defaults.DNS.Endpoint
	}
}

func (c *Config) normalizeNodeLibrary() {
	if c.Node.Server == "" && len(c.Nodes) > 0 {
		c.Node = c.Nodes[0]
	}
	if c.Node.Server == "" {
		return
	}
	key := c.Node.Key()
	for index := range c.Nodes {
		if c.Nodes[index].Key() == key {
			c.Nodes[index] = c.Node
			return
		}
	}
	c.Nodes = append(c.Nodes, c.Node)
}

const legacyUpstreamPlaceholder = "proxy.corp.example"

// normalizeUpstream fills missing fields one by one so that a partial update
// never silently resets the host or credentials to the defaults.
func (c *Config) normalizeUpstream() {
	if c.Upstream == (Upstream{}) {
		c.Upstream = DefaultUpstream()
		return
	}
	// Versions up to 0.4.6 saved the reserved placeholder proxy.corp.example
	// (RFC 2606) as the default upstream; it can never be a real proxy.
	if strings.EqualFold(c.Upstream.Host, legacyUpstreamPlaceholder) {
		c.Upstream.Host, c.Upstream.Port = "", 0
		if strings.Contains(strings.ToLower(c.Upstream.ProbeURL), legacyUpstreamPlaceholder) {
			c.Upstream.ProbeURL = ""
		}
	}
	def := DefaultUpstream()
	if c.Upstream.Mode == "" {
		c.Upstream.Mode = def.Mode
	}
	if c.Upstream.Type == "" {
		c.Upstream.Type = def.Type
	}
	if c.Upstream.TimeoutSeconds <= 0 {
		c.Upstream.TimeoutSeconds = def.TimeoutSeconds
	}
	if c.Upstream.IntervalSeconds <= 0 {
		c.Upstream.IntervalSeconds = def.IntervalSeconds
	}
}

func (c *Config) normalizeDNS() {
	if reflect.ValueOf(c.DNS).IsZero() {
		c.DNS = DefaultDNSConfig()
		return
	}
	def := DefaultDNSConfig()
	if c.DNS.Mode == "" {
		c.DNS.Mode = def.Mode
	}
	if c.DNS.TUNAddress == "" {
		c.DNS.TUNAddress = def.TUNAddress
	}
	if c.DNS.DNSAddress == "" {
		c.DNS.DNSAddress = def.DNSAddress
	}
	if c.DNS.Strategy == "" {
		c.DNS.Strategy = def.Strategy
	}
	fill := func(up *DNSUpstream, def DNSUpstream) {
		if up.Tag == "" {
			up.Tag = def.Tag
		}
		if up.Type == "" {
			up.Type = def.Type
		}
	}
	fill(&c.DNS.Domestic, def.Domestic)
	fill(&c.DNS.Remote, def.Remote)
	fill(&c.DNS.Bootstrap, def.Bootstrap)
	fill(&c.DNS.Company, def.Company)
}

func (c *Config) Normalize() {
	if c.Version == 0 {
		c.Version = Version
	}
	c.normalizeLANGateway()
	c.normalizeNodeLibrary()
	if c.Node.Protocol == "" && c.Node.Server != "" {
		c.Node.Protocol = "trojan"
	}
	c.normalizeUpstream()
	if !c.Split.Mode.Valid() {
		c.Split.Mode = ModeSmart
	}
	if c.Split.Policy.Domains == nil {
		c.Split.Policy.Domains = map[Action][]string{}
	}
	if c.Split.Policy.IPs == nil {
		c.Split.Policy.IPs = map[Action][]string{}
	}
	if c.Split.Policy.RuleSets == nil {
		c.Split.Policy.RuleSets = map[Action][]string{}
	}
	if c.Bridge.Policies == nil {
		c.Bridge = DefaultBridgeConfig()
	}
	if c.Bridge.Trusted == nil {
		c.Bridge.Trusted = map[NetworkMode][]string{}
	}
	for _, mode := range NetworkModes {
		if _, ok := c.Bridge.Policies[mode]; !ok {
			def := DefaultBridgeConfig().Policies[mode]
			c.Bridge.Policies[mode] = def
		}
	}
	c.normalizeDNS()
	if len(c.Sources.Sources) == 0 {
		c.Sources = DefaultSourceConfig()
	}
}

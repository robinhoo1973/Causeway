package app

import (
	"encoding/json"
	"fmt"

	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/platform"
)

type Backend interface {
	Status() ServiceStatus
	ImportNode(string) (core.NodeView, error)
	SaveNode(core.Node) (core.NodeView, error)
	Nodes() []core.NodeView
	ActivateNode(string) (core.NodeView, error)
	TestNode() (CheckResult, error)
	SaveUpstream(core.Upstream) error
	SaveSplit(core.SplitConfig) error
	SetSplitMode(core.SplitMode) error
	SaveBridge(core.BridgeConfig) error
	SaveDNS(core.DNSConfig) error
	SaveLANGateway(core.LANGatewayConfig) error
	SaveSources(core.SourceConfig) error
	Apply() (ApplyResult, error)
	StopService() error
	RestartService(string) error
	Logs(int) (string, error)
	RefreshSources() (string, error)
	ReconcileNetwork() (NetworkState, error)
	ProbeUpstream() (ProbeResult, error)
	ProbeSites() (SiteProbeResult, error)
	DNSLeakTest() (LeakResult, error)
	RestoreDNS() (string, error)
	TrustNetwork(core.NetworkMode) error
	DeleteNode(string) error
	PinNetwork(core.NetworkMode) error
	UnpinNetwork() error
	// SaveSection replaces one config section (upstream, split, bridge, dns,
	// lan, sources) from JSON; a non-empty rev must match the section's
	// revision in Status or the save fails with CodeConflict.
	SaveSection(section string, data json.RawMessage, rev string) error
	Close() error
}

func NewBackend() (Backend, error) {
	if platform.IsElevated() {
		return New(), nil
	}
	return NewRemote()
}

func (s *Service) Close() error { return nil }

var _ Backend = (*Service)(nil)
var _ Backend = (*Remote)(nil)

func unsupportedPlatform() error {
	return fmt.Errorf("当前平台不支持该操作")
}

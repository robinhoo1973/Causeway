package app

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/core"
)

type ProbeResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Detail    string `json:"detail"`
}

// NetworkState (state/network.json) is the network mode the runtime config is
// rendered for, plus what automatic detection has seen. It is only changed
// under state/network.lock.
type NetworkState struct {
	Mode core.NetworkMode `json:"mode"`
	// Fingerprint identifies the network of the latest sample; ModeFingerprint
	// the network on which Mode was last confirmed by detection.
	Fingerprint     string    `json:"fingerprint,omitempty"`
	ModeFingerprint string    `json:"mode_fingerprint,omitempty"`
	Detail          string    `json:"detail,omitempty"`
	CheckedAt       time.Time `json:"checked_at"`
	// Pinned keeps Mode until UnpinNetwork. Detection still runs and records
	// Observed, but never switches the mode.
	Pinned   bool             `json:"pinned,omitempty"`
	Observed core.NetworkMode `json:"observed,omitempty"`
	// Inconclusive is set when the latest sample could not be trusted (no
	// default route, link DNS not answering); the mode was kept.
	Inconclusive bool `json:"inconclusive,omitempty"`
	// Candidate is a different mode seen by automatic detection that has not
	// been confirmed by a second sample yet.
	Candidate   core.NetworkMode `json:"candidate,omitempty"`
	CandidateAt time.Time        `json:"candidate_at,omitzero"`
}

const (
	// A mode seen by automatic detection replaces the current one only when a
	// second sample at least networkConfirmAfter later agrees, so one failed
	// probe of a flaky office proxy does not restart the data plane twice.
	networkConfirmAfter = 20 * time.Second
	// A candidate older than this (the machine slept, the daemon stopped) no
	// longer counts as the first sample.
	networkCandidateTTL = 10 * time.Minute

	directProbeTarget = "example.com:443"
	portalProbeURL    = "http://captive.apple.com/hotspot-detect.html"
	directProbeTime   = 5 * time.Second
)

// networkSample is the result of probing the network once.
type networkSample struct {
	Mode         core.NetworkMode
	Detail       string
	Fingerprint  string
	Inconclusive bool
}

// effectiveMode is the mode a state renders the runtime for.
func effectiveMode(mode core.NetworkMode) core.NetworkMode {
	if mode.Valid() {
		return mode
	}
	return core.NetworkOffice
}

// applySample folds a sample into state and reports whether Mode changed.
// force (a user asked to re-detect) accepts a conclusive sample at once.
// Without it, a new mode is accepted at once only on a different network
// (default route changed) and otherwise after a confirming second sample;
// "unknown", which blocks all traffic, always needs confirmation.
func applySample(state *NetworkState, sample networkSample, now time.Time, force bool) bool {
	state.CheckedAt = now
	state.Inconclusive = sample.Inconclusive
	if sample.Fingerprint != "" {
		state.Fingerprint = sample.Fingerprint
	}
	current := effectiveMode(state.Mode)
	if sample.Inconclusive {
		state.Detail = fmt.Sprintf("检测未得出结论（%s），保持%s", sample.Detail, current.Label())
		return false
	}
	state.Observed = sample.Mode
	if state.Pinned {
		state.Candidate, state.CandidateAt = "", time.Time{}
		if sample.Mode == current {
			state.Detail = fmt.Sprintf("已固定为%s · %s", current.Label(), sample.Detail)
		} else {
			state.Detail = fmt.Sprintf("已固定为%s · 检测结果为%s（%s），解除固定后生效", current.Label(), sample.Mode.Label(), sample.Detail)
		}
		return false
	}
	if sample.Mode == state.Mode {
		state.Candidate, state.CandidateAt = "", time.Time{}
		state.ModeFingerprint = sample.Fingerprint
		state.Detail = sample.Detail
		return false
	}
	age := now.Sub(state.CandidateAt)
	confirmed := state.Candidate == sample.Mode && age >= networkConfirmAfter && age <= networkCandidateTTL
	movedNetwork := sample.Fingerprint != "" && sample.Fingerprint != state.ModeFingerprint
	accept := force || !state.Mode.Valid() || confirmed || (movedNetwork && sample.Mode != core.NetworkUnknown)
	if !accept {
		if state.Candidate != sample.Mode || age < 0 || age > networkCandidateTTL {
			state.Candidate, state.CandidateAt = sample.Mode, now
		}
		state.Detail = fmt.Sprintf("%s · 等待再次确认后切换到%s", sample.Detail, sample.Mode.Label())
		return false
	}
	state.Mode, state.ModeFingerprint = sample.Mode, sample.Fingerprint
	state.Candidate, state.CandidateAt = "", time.Time{}
	state.Detail = sample.Detail
	return true
}

func (s *Service) readNetworkState() (NetworkState, error) {
	var state NetworkState
	data, err := os.ReadFile(s.Store.Paths.State("network.json"))
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(data, &state)
	return state, err
}

// updateNetworkState is the only writer of network.json: a locked
// read-modify-write, so the daemon, the helper and the CLI cannot lose each
// other's pins or confirmation progress.
func (s *Service) updateNetworkState(mutate func(*NetworkState) error) (NetworkState, error) {
	if err := s.Store.Paths.EnsureState(); err != nil {
		return NetworkState{}, err
	}
	unlock, err := config.LockPath(s.Store.Paths.State("network.lock"))
	if err != nil {
		return NetworkState{}, err
	}
	defer unlock()
	state, err := s.readNetworkState()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// A damaged state file is replaced instead of blocking detection.
		state = NetworkState{}
	}
	if err := mutate(&state); err != nil {
		return state, err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return state, err
	}
	return state, config.AtomicWrite(s.Store.Paths.State("network.json"), append(data, '\n'), 0o600)
}

// NetworkMode is the mode the next runtime config is rendered for.
func (s *Service) NetworkMode() core.NetworkMode {
	state, err := s.readNetworkState()
	if err != nil {
		return core.NetworkOffice
	}
	return effectiveMode(state.Mode)
}

// ReconcileNetwork re-detects the network on request: a conclusive result
// replaces the mode at once unless it is pinned, and a running data plane
// whose deployed mode no longer matches is restarted.
func (s *Service) ReconcileNetwork() (NetworkState, error) {
	return s.reconcileNetwork(true)
}

// AutoReconcileNetwork is the causewayd tick. It needs a confirming second
// sample before switching on the same network, and skips the restart when
// another deploy operation holds the lock (that operation renders the
// current mode itself; the next tick re-checks).
func (s *Service) AutoReconcileNetwork() (NetworkState, error) {
	return s.reconcileNetwork(false)
}

func (s *Service) reconcileNetwork(force bool) (NetworkState, error) {
	sample := s.sampleNetwork()
	changed := false
	state, err := s.updateNetworkState(func(state *NetworkState) error {
		changed = applySample(state, sample, time.Now(), force)
		return nil
	})
	if err != nil {
		return state, err
	}
	return state, s.redeployForNetwork(state, changed, !force)
}

// redeployForNetwork restarts a running data plane whose deployed mode differs
// from the current one. A pinned mode is never deployed implicitly: pinning
// without applying must not take effect on the next daemon tick.
func (s *Service) redeployForNetwork(state NetworkState, changed, background bool) error {
	if state.Pinned {
		return nil
	}
	mode := effectiveMode(state.Mode)
	if record, ok := s.readDeployRecord(); ok && record.Mode.Valid() {
		if record.Mode == mode {
			return nil
		}
	} else if !changed {
		return nil
	}
	service := s.dataPlaneState()
	if !service.OK && service.Active != "activating" {
		return nil
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	unlock, err := s.deployLock(false)
	if err != nil {
		if background && ErrorCode(err) == CodeBusy {
			return nil
		}
		return err
	}
	defer unlock()
	if _, err := s.publishRuntime(false); err != nil {
		return fmt.Errorf("网络模式变为%s，但新运行配置未通过检查，数据面保持原配置：%w", mode.Label(), err)
	}
	if err := s.restartDataPlane(); err != nil {
		return fmt.Errorf("网络模式变为%s，重启数据面失败：%w", mode.Label(), err)
	}
	return nil
}

// PinNetwork fixes the network mode until UnpinNetwork. Like other saved
// settings it is deployed by the next apply or data-plane start.
func (s *Service) PinNetwork(mode core.NetworkMode) error {
	if !mode.Valid() {
		return &Error{Code: CodeInvalid, Field: "mode", Message: fmt.Sprintf("网络模式无效: %q", mode)}
	}
	_, err := s.updateNetworkState(func(state *NetworkState) error {
		state.Mode, state.Pinned = mode, true
		state.Candidate, state.CandidateAt = "", time.Time{}
		state.Detail = "已手动固定为" + mode.Label()
		return nil
	})
	return err
}

// UnpinNetwork returns the mode to automatic detection. The mode is kept
// until detection finds a different one.
func (s *Service) UnpinNetwork() error {
	_, err := s.updateNetworkState(func(state *NetworkState) error {
		if !state.Pinned {
			return nil
		}
		state.Pinned = false
		state.Detail = "已解除固定，下次检测时自动判断"
		return nil
	})
	return err
}

// probeEnv dials like the data plane's own outbounds (sing-box
// auto_detect_interface): bound to the default-route interface, so probes
// never pass through Causeway's TUN and its rules for the current mode. On
// Linux its resolver asks that link's DNS servers directly.
type probeEnv struct {
	iface   string
	gateway string
	dialer  net.Dialer
	// problem makes a sample inconclusive unless the upstream proxy answered.
	problem string
}

func (env probeEnv) dialerWith(timeout time.Duration) *net.Dialer {
	dialer := env.dialer
	dialer.Timeout = timeout
	return &dialer
}

// probeOutcome is a probe result plus the error that made it fail.
type probeOutcome struct {
	ProbeResult
	err error
}

func failedProbe(start time.Time, err error, detail string) probeOutcome {
	if detail == "" {
		detail = err.Error()
	}
	return probeOutcome{ProbeResult: ProbeResult{LatencyMS: time.Since(start).Milliseconds(), Detail: detail}, err: err}
}

var errUpstreamUnset = errors.New("上游代理未配置")

func (s *Service) ProbeUpstream() (ProbeResult, error) {
	cfg := s.Config()
	outcome := probeUpstream(s.newProbeEnv(cfg), cfg.Upstream)
	if errors.Is(outcome.err, errUpstreamUnset) {
		return ProbeResult{}, outcome.err
	}
	return outcome.ProbeResult, nil
}

func probeUpstream(env probeEnv, up core.Upstream) probeOutcome {
	start := time.Now()
	if up.Host == "" || up.Port <= 0 {
		return failedProbe(start, errUpstreamUnset, "")
	}
	timeout := time.Duration(up.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	address := net.JoinHostPort(up.Host, fmt.Sprint(up.Port))
	conn, err := env.dialerWith(timeout).Dial("tcp", address)
	if err != nil {
		return failedProbe(start, err, "")
	}
	defer conn.Close()
	if strings.EqualFold(up.Type, "socks5") {
		return probeOutcome{ProbeResult: ProbeResult{OK: true, LatencyMS: time.Since(start).Milliseconds(), Detail: "TCP 可达（SOCKS5）"}}
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	request := fmt.Sprintf("OPTIONS * HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", address)
	if _, err := io.WriteString(conn, request); err != nil {
		return failedProbe(start, err, "")
	}
	line, err := bufio.NewReader(io.LimitReader(conn, 4096)).ReadString('\n')
	if err != nil {
		return failedProbe(start, err, "读取代理响应失败: "+err.Error())
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "HTTP/") {
		return failedProbe(start, errors.New("not an HTTP proxy"), "非 HTTP 代理响应: "+line)
	}
	return probeOutcome{ProbeResult: ProbeResult{OK: true, LatencyMS: time.Since(start).Milliseconds(), Detail: line}}
}

func probeDirect(env probeEnv) probeOutcome {
	start := time.Now()
	conn, err := tls.DialWithDialer(env.dialerWith(directProbeTime), "tcp", directProbeTarget, &tls.Config{MinVersion: tls.VersionTLS12})
	if err != nil {
		return failedProbe(start, err, "")
	}
	_ = conn.Close()
	return probeOutcome{ProbeResult: ProbeResult{OK: true, LatencyMS: time.Since(start).Milliseconds(), Detail: directProbeTarget + " TLS 可用"}}
}

// probePortal reports OK when the captive-portal check page was replaced or
// redirected. It runs independently of the TLS probe because a portal
// usually blocks HTTPS until the user logs in.
func probePortal(env probeEnv) probeOutcome {
	start := time.Now()
	client := &http.Client{
		Timeout: directProbeTime,
		Transport: &http.Transport{
			Proxy: nil, DialContext: env.dialerWith(directProbeTime).DialContext,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(portalProbeURL)
	if err != nil {
		return failedProbe(start, err, "")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	detected := resp.StatusCode >= 300 || !strings.Contains(string(body), "Success")
	return probeOutcome{ProbeResult: ProbeResult{OK: detected, LatencyMS: time.Since(start).Milliseconds(), Detail: resp.Status}}
}

func isDNSFailure(err error) bool {
	var dnsErr *net.DNSError
	return err != nil && errors.As(err, &dnsErr)
}

// classifyNetwork turns probe outcomes into a sample. A reachable company
// proxy decides alone; otherwise the probes only count when the probing
// itself worked.
func classifyNetwork(env probeEnv, upstream, direct, portal probeOutcome) networkSample {
	switch {
	case upstream.OK:
		return networkSample{Mode: core.NetworkOffice, Detail: "公司代理可达 · " + upstream.Detail}
	case env.problem != "":
		return networkSample{Inconclusive: true, Detail: env.problem}
	case portal.OK:
		return networkSample{Mode: core.NetworkHotel, Detail: "检测到认证门户（" + portal.Detail + "）"}
	case direct.OK:
		return networkSample{Mode: core.NetworkHome, Detail: "公司代理不可达 · 直连 HTTPS 可用"}
	case isDNSFailure(direct.err) && isDNSFailure(portal.err):
		return networkSample{Inconclusive: true, Detail: "出口网络的 DNS 没有应答"}
	default:
		return networkSample{Mode: core.NetworkUnknown, Detail: "公司代理不可达 · 直连 HTTPS 不可用"}
	}
}

// sampleNetwork runs the three probes in parallel and classifies them.
func (s *Service) sampleNetwork() networkSample {
	cfg := s.Config()
	env := s.newProbeEnv(cfg)
	var upstream, direct, portal probeOutcome
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); upstream = probeUpstream(env, cfg.Upstream) }()
	go func() { defer wg.Done(); direct = probeDirect(env) }()
	go func() { defer wg.Done(); portal = probePortal(env) }()
	wg.Wait()
	sample := classifyNetwork(env, upstream, direct, portal)
	sample.Fingerprint = networkFingerprint(env.iface, env.gateway)
	return sample
}

// failingResolver is used when no DNS server of the outgoing link is known:
// probes then fail as DNS failures (inconclusive) instead of silently using
// a resolver that may route through the TUN.
func failingResolver() *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("出口网络没有可用的 DNS 服务器")
	}}
}

func networkFingerprint(iface, gateway string) string {
	mac := interfaceMAC(iface)
	if iface == "" && gateway == "" && mac == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(iface + "|" + gateway + "|" + mac))
	return hex.EncodeToString(sum[:])
}

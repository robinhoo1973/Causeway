package app

import (
	"bufio"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/platform"
)

type ProbeResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Detail    string `json:"detail"`
}

type NetworkState struct {
	Mode        core.NetworkMode `json:"mode"`
	Fingerprint string           `json:"fingerprint,omitempty"`
	Detail      string           `json:"detail,omitempty"`
	CheckedAt   time.Time        `json:"checked_at"`
}

func (s *Service) ProbeUpstream() (ProbeResult, error) {
	cfg := s.Config()
	up := cfg.Upstream
	if up.Host == "" || up.Port <= 0 {
		return ProbeResult{}, fmt.Errorf("上游代理未配置")
	}
	timeout := time.Duration(up.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	start := time.Now()
	address := net.JoinHostPort(up.Host, fmt.Sprint(up.Port))
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return ProbeResult{OK: false, LatencyMS: time.Since(start).Milliseconds(), Detail: err.Error()}, nil
	}
	defer conn.Close()
	if strings.EqualFold(up.Type, "socks5") {
		return ProbeResult{OK: true, LatencyMS: time.Since(start).Milliseconds(), Detail: "TCP 可达（SOCKS5）"}, nil
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	request := fmt.Sprintf("OPTIONS * HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", address)
	if _, err := io.WriteString(conn, request); err != nil {
		return ProbeResult{OK: false, LatencyMS: time.Since(start).Milliseconds(), Detail: err.Error()}, nil
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return ProbeResult{OK: false, LatencyMS: time.Since(start).Milliseconds(), Detail: "读取代理响应失败: " + err.Error()}, nil
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "HTTP/") {
		return ProbeResult{OK: false, LatencyMS: time.Since(start).Milliseconds(), Detail: "非 HTTP 代理响应: " + line}, nil
	}
	return ProbeResult{OK: true, LatencyMS: time.Since(start).Milliseconds(), Detail: line}, nil
}

func (s *Service) ProbeDirect() ProbeResult {
	start := time.Now()
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", "example.com:443", &tls.Config{MinVersion: tls.VersionTLS12})
	if err != nil {
		return ProbeResult{OK: false, LatencyMS: time.Since(start).Milliseconds(), Detail: err.Error()}
	}
	_ = conn.Close()
	return ProbeResult{OK: true, LatencyMS: time.Since(start).Milliseconds(), Detail: "example.com:443 TLS 可用"}
}

func (s *Service) DetectNetwork() (NetworkState, error) {
	upstream, probeErr := s.ProbeUpstream()
	if probeErr != nil {
		upstream = ProbeResult{OK: false, Detail: probeErr.Error()}
	}
	direct := s.ProbeDirect()
	state := NetworkState{CheckedAt: time.Now(), Fingerprint: linuxFingerprint()}
	switch {
	case upstream.OK:
		state.Mode = core.NetworkOffice
		state.Detail = fmt.Sprintf("公司代理可达 · %s", upstream.Detail)
	case direct.OK:
		if portalDetected() {
			state.Mode = core.NetworkHotel
			state.Detail = "检测到门户重定向"
		} else {
			state.Mode = core.NetworkHome
			state.Detail = "公司代理不可达 · 直连 HTTPS 可用"
		}
	default:
		state.Mode = core.NetworkUnknown
		state.Detail = "公司代理不可达 · 直连 HTTPS 不可用"
	}
	if !state.Mode.Valid() {
		state.Mode = core.NetworkUnknown
	}
	data, _ := json.MarshalIndent(state, "", "  ")
	if err := config.AtomicWrite(s.Store.Paths.State("network.json"), append(data, '\n'), 0o600); err != nil {
		return state, err
	}
	return state, nil
}

func (s *Service) ReconcileNetwork() (NetworkState, error) {
	before := s.NetworkMode()
	state, err := s.DetectNetwork()
	if err != nil {
		return state, err
	}
	if state.Mode != before {
		service := platform.SystemctlShow("causeway.service")
		if service.OK || service.Active == "activating" {
			_ = platform.Systemctl("restart", "causeway.service")
		}
	}
	return state, nil
}

func portalDetected() bool {
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{Proxy: nil},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get("http://captive.apple.com/hotspot-detect.html")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode >= 300 || !strings.Contains(string(body), "Success")
}

func linuxFingerprint() string {
	iface, gateway := defaultRoute()
	mac := ""
	if iface != "" {
		if data, err := os.ReadFile(filepath.Join("/sys/class/net", iface, "address")); err == nil {
			mac = strings.TrimSpace(string(data))
		}
	}
	if iface == "" && gateway == "" && mac == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(iface + "|" + gateway + "|" + mac))
	return hex.EncodeToString(sum[:])
}

func defaultRoute() (string, string) {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return "", ""
	}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Scan()
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 || fields[1] != "00000000" {
			continue
		}
		gateway := parseHexIPv4(fields[2])
		return fields[0], gateway
	}
	return "", ""
}

func parseHexIPv4(value string) string {
	if len(value) != 8 {
		return ""
	}
	var octets [4]int
	for i := 0; i < 4; i++ {
		var octet int
		_, err := fmt.Sscanf(value[i*2:i*2+2], "%02x", &octet)
		if err != nil {
			return ""
		}
		octets[3-i] = octet
	}
	return fmt.Sprintf("%d.%d.%d.%d", octets[0], octets[1], octets[2], octets[3])
}

package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robinhoo1973/causeway/internal/core"
)

// Remote talks to the privileged helper over its stdin/stdout. Requests carry
// IDs, so slow calls (rule downloads, apply) never block status refreshes.
type Remote struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[uint64]chan helperResponse
	nextID    atomic.Uint64
	done      chan struct{} // closed when the helper's stdout ends
	doneErr   error
	exited    chan struct{} // closed after cmd.Wait returns
	stderr    *tailBuffer
	closeOnce sync.Once
}

const (
	remoteDefaultTimeout = 2 * time.Minute
	// The first request waits for the user to authenticate with sudo/pkexec.
	remoteAuthTimeout    = 5 * time.Minute
	remoteSourcesTimeout = 11 * time.Minute
	remoteStderrLimit    = 8 << 10
)

func remoteTimeout(method string) time.Duration {
	if method == "sources.refresh" {
		return remoteSourcesTimeout
	}
	return remoteDefaultTimeout
}

// tailBuffer keeps the last max bytes written to it; it is safe for the
// concurrent writes done by os/exec and reads done by callers.
type tailBuffer struct {
	mu   sync.Mutex
	data []byte
	max  int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.max {
		b.data = append([]byte(nil), b.data[len(b.data)-b.max:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}

func NewRemote() (*Remote, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{}
	command := ""
	extraEnv := []string{}
	askpassDir := ""
	if override := os.Getenv("CAUSEWAY_HELPER_CMD"); override != "" {
		fields := strings.Fields(override)
		if len(fields) == 0 {
			return nil, fmt.Errorf("CAUSEWAY_HELPER_CMD is empty")
		}
		command = fields[0]
		args = append(args, fields[1:]...)
	} else if _, err := exec.LookPath("sudo"); err == nil {
		command = "sudo"
		args = append(args, "-A")
		askpass := "/usr/bin/causeway-askpass"
		if _, err := os.Stat(askpass); err != nil {
			sibling := filepath.Join(filepath.Dir(exe), "causeway-askpass")
			if _, siblingErr := os.Stat(sibling); siblingErr == nil {
				askpass = sibling
			}
		}
		if _, err := os.Stat(askpass); err != nil {
			askpassDir, err = os.MkdirTemp("", "causeway-askpass-")
			if err != nil {
				return nil, err
			}
			askpass = filepath.Join(askpassDir, "causeway-askpass")
			if err := os.Symlink(exe, askpass); err != nil {
				_ = os.RemoveAll(askpassDir)
				return nil, err
			}
		}
		extraEnv = append(extraEnv, "SUDO_ASKPASS="+askpass)
	} else if _, err := exec.LookPath("pkexec"); err == nil {
		command = "pkexec"
	} else {
		return nil, fmt.Errorf("未找到 sudo/pkexec；无法请求管理员权限")
	}
	if askpassDir != "" {
		// sudo only needs the askpass link while authenticating, which
		// completes before the first response arrives.
		defer os.RemoveAll(askpassDir)
	}
	args = append(args, exe, "helper")
	cmd := exec.Command(command, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &tailBuffer{max: remoteStderrLimit}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动特权后端失败: %w", err)
	}
	remote := newRemoteConn(stdin, stdout, stderr)
	remote.cmd = cmd
	go func() {
		<-remote.done
		_ = cmd.Wait()
		close(remote.exited)
	}()
	var status ServiceStatus
	if err := remote.callTimeout("status", nil, &status, remoteAuthTimeout); err != nil {
		_ = remote.Close()
		return nil, err
	}
	return remote, nil
}

// newRemoteConn wires a client to a helper's pipes and starts the reader.
func newRemoteConn(stdin io.WriteCloser, stdout io.Reader, stderr *tailBuffer) *Remote {
	if stderr == nil {
		stderr = &tailBuffer{max: remoteStderrLimit}
	}
	r := &Remote{
		stdin: stdin, stderr: stderr,
		pending: map[uint64]chan helperResponse{},
		done:    make(chan struct{}),
		exited:  make(chan struct{}),
	}
	go r.readLoop(stdout)
	return r
}

func (r *Remote) readLoop(stdout io.Reader) {
	reader := bufio.NewReaderSize(stdout, 64<<10)
	var err error
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var response helperResponse
			if json.Unmarshal(line, &response) == nil {
				r.deliver(response)
			}
		}
		if readErr != nil {
			err = readErr
			break
		}
	}
	r.pendingMu.Lock()
	r.doneErr = err
	close(r.done)
	r.pendingMu.Unlock()
}

func (r *Remote) deliver(response helperResponse) {
	r.pendingMu.Lock()
	ch := r.pending[response.ID]
	delete(r.pending, response.ID)
	r.pendingMu.Unlock()
	if ch != nil {
		ch <- response
	}
}

func (r *Remote) call(method string, params, result any) error {
	return r.callTimeout(method, params, result, remoteTimeout(method))
}

func (r *Remote) callTimeout(method string, params, result any, timeout time.Duration) error {
	request := helperRequest{ID: r.nextID.Add(1), Method: method}
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return err
		}
		request.Params = data
	}
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if len(data) > helperMaxLine {
		return &Error{Code: CodeInvalid, Message: fmt.Sprintf("请求超过 %d 字节，未发送", helperMaxLine)}
	}
	ch := make(chan helperResponse, 1)
	r.pendingMu.Lock()
	select {
	case <-r.done:
		r.pendingMu.Unlock()
		return r.helperError(r.doneErr)
	default:
	}
	r.pending[request.ID] = ch
	r.pendingMu.Unlock()
	defer func() {
		r.pendingMu.Lock()
		delete(r.pending, request.ID)
		r.pendingMu.Unlock()
	}()
	r.writeMu.Lock()
	_, err = r.stdin.Write(append(data, '\n'))
	r.writeMu.Unlock()
	if err != nil {
		return r.helperError(err)
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var response helperResponse
	select {
	case response = <-ch:
	case <-r.done:
		select {
		case response = <-ch:
		default:
			return r.helperError(r.doneErr)
		}
	case <-timer.C:
		return &Error{Code: CodeUnavailable, Message: fmt.Sprintf("特权后端在 %s 内没有响应（%s）", timeout, method)}
	}
	if !response.OK {
		if response.Error == "" {
			response.Error = "未知错误"
		}
		if response.Code == "" {
			response.Code = CodeInternal
		}
		return &Error{Code: response.Code, Field: response.Field, Message: response.Error}
	}
	if result != nil && len(response.Result) > 0 {
		if err := json.Unmarshal(response.Result, result); err != nil {
			return err
		}
	}
	return nil
}

func (r *Remote) helperError(err error) error {
	if r.cmd != nil {
		// cmd.Wait finishes copying stderr; give it a moment so the
		// reason (wrong password, crash message) is part of the error.
		select {
		case <-r.exited:
		case <-time.After(time.Second):
		}
	}
	detail := strings.TrimSpace(r.stderr.String())
	switch {
	case detail != "":
		detail = "特权后端不可用: " + detail
	case err == nil || errors.Is(err, io.EOF):
		detail = "特权后端不可用（授权取消或进程已退出）"
	default:
		detail = "特权后端不可用（授权取消或进程已退出）: " + err.Error()
	}
	return &Error{Code: CodeUnavailable, Message: detail}
}

// Close ends the session: closing stdin lets the helper finish accepted
// requests and exit; a helper that does not exit in time is killed.
func (r *Remote) Close() error {
	r.closeOnce.Do(func() {
		_ = r.stdin.Close()
		if r.cmd == nil {
			return
		}
		select {
		case <-r.exited:
		case <-time.After(2 * time.Second):
			if r.cmd.Process != nil {
				_ = r.cmd.Process.Kill()
			}
			select {
			case <-r.exited:
			case <-time.After(2 * time.Second):
			}
		}
	})
	return nil
}

// Status never fails; when the backend is unreachable it returns an empty
// status with BackendError set so that UIs can show the problem and refuse
// to edit.
func (r *Remote) Status() ServiceStatus {
	var out ServiceStatus
	if err := r.call("status", nil, &out); err != nil {
		out = ServiceStatus{BackendError: err.Error()}
	}
	out.Normalize()
	return out
}

func (r *Remote) ImportNode(raw string) (core.NodeView, error) {
	var out core.NodeView
	err := r.call("node.import", map[string]string{"url": raw}, &out)
	return out, err
}

func (r *Remote) SaveNode(node core.Node) (core.NodeView, error) {
	var out core.NodeView
	err := r.call("node.save", node, &out)
	return out, err
}

func (r *Remote) Nodes() (out []core.NodeView) {
	if err := r.call("nodes.list", nil, &out); err != nil {
		return nil
	}
	return out
}

func (r *Remote) ActivateNode(name string) (core.NodeView, error) {
	var out core.NodeView
	err := r.call("node.activate", map[string]string{"name": name}, &out)
	return out, err
}

func (r *Remote) TestNode() (CheckResult, error) {
	var out CheckResult
	err := r.call("node.test", nil, &out)
	return out, err
}

func (r *Remote) SaveUpstream(up core.Upstream) error {
	return r.call("upstream.save", up, nil)
}

func (r *Remote) SaveSplit(split core.SplitConfig) error {
	return r.call("split.save", split, nil)
}

func (r *Remote) SetSplitMode(mode core.SplitMode) error {
	return r.call("split.mode", map[string]any{"mode": mode}, nil)
}

func (r *Remote) SaveBridge(bridge core.BridgeConfig) error {
	return r.call("bridge.save", bridge, nil)
}

func (r *Remote) SaveDNS(dns core.DNSConfig) error {
	return r.call("dns.save", dns, nil)
}

func (r *Remote) SaveLANGateway(gateway core.LANGatewayConfig) error {
	return r.call("lan.save", gateway, nil)
}

func (r *Remote) SaveSources(sources core.SourceConfig) error {
	return r.call("sources.save", sources, nil)
}

func (r *Remote) Apply() (ApplyResult, error) {
	var out ApplyResult
	err := r.call("apply", nil, &out)
	return out, err
}

func (r *Remote) StopService() error {
	return r.call("service.stop", nil, nil)
}

func (r *Remote) RestartService(name string) error {
	return r.call("service.restart", map[string]string{"name": name}, nil)
}

func (r *Remote) Logs(lines int) (string, error) {
	var out string
	err := r.call("logs", map[string]int{"lines": lines}, &out)
	return out, err
}

func (r *Remote) RefreshSources() (string, error) {
	var message string
	err := r.call("sources.refresh", nil, &message)
	return message, err
}

func (r *Remote) ReconcileNetwork() (NetworkState, error) {
	var out NetworkState
	err := r.call("network.reconcile", nil, &out)
	return out, err
}

func (r *Remote) ProbeUpstream() (ProbeResult, error) {
	var out ProbeResult
	err := r.call("upstream.probe", nil, &out)
	return out, err
}

func (r *Remote) ProbeSites() (SiteProbeResult, error) {
	var out SiteProbeResult
	err := r.call("sites.probe", nil, &out)
	return out, err
}

func (r *Remote) DNSLeakTest() (LeakResult, error) {
	var out LeakResult
	err := r.call("dns.leak", nil, &out)
	return out, err
}

func (r *Remote) RestoreDNS() (string, error) {
	var out string
	err := r.call("dns.restore", nil, &out)
	return out, err
}

func (r *Remote) TrustNetwork(mode core.NetworkMode) error {
	return r.call("bridge.trust", map[string]any{"mode": mode}, nil)
}

func (r *Remote) DeleteNode(name string) error {
	return r.call("node.delete", map[string]string{"name": name}, nil)
}

func (r *Remote) PinNetwork(mode core.NetworkMode) error {
	return r.call("network.pin", map[string]any{"mode": mode}, nil)
}

func (r *Remote) UnpinNetwork() error {
	return r.call("network.unpin", nil, nil)
}

func (r *Remote) SaveSection(section string, data json.RawMessage, rev string) error {
	return r.call("section.save", map[string]any{"section": section, "data": data, "revision": rev}, nil)
}

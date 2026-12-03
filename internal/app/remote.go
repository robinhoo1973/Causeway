package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/robinhoo1973/causeway/internal/core"
)

type Remote struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr *strings.Builder
}

func NewRemote() (*Remote, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{}
	command := ""
	extraEnv := []string{}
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
			dir, err := os.MkdirTemp("", "causeway-askpass-")
			if err != nil {
				return nil, err
			}
			askpass = dir + "/causeway-askpass"
			if err := os.Symlink(exe, askpass); err != nil {
				return nil, err
			}
		}
		extraEnv = append(extraEnv, "SUDO_ASKPASS="+askpass)
	} else if _, err := exec.LookPath("pkexec"); err == nil {
		command = "pkexec"
	} else {
		return nil, fmt.Errorf("未找到 sudo/pkexec；无法请求管理员权限")
	}
	args = append(args, exe, "helper")
	cmd := exec.Command(command, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &strings.Builder{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动特权后端失败: %w", err)
	}
	remote := &Remote{
		cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdout), stderr: stderr,
	}
	var status ServiceStatus
	if err := remote.call("status", nil, &status); err != nil {
		_ = remote.Close()
		return nil, err
	}
	return remote, nil
}

func (r *Remote) call(method string, params, result any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	request := helperRequest{Method: method}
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
	if _, err := r.stdin.Write(append(data, '\n')); err != nil {
		return r.helperError(err)
	}
	line, err := r.stdout.ReadBytes('\n')
	if err != nil {
		return r.helperError(err)
	}
	var response helperResponse
	if err := json.Unmarshal(line, &response); err != nil {
		return fmt.Errorf("后端响应无效: %w", err)
	}
	if !response.OK {
		if response.Error == "" {
			response.Error = "未知错误"
		}
		return fmt.Errorf("%s", response.Error)
	}
	if result != nil && len(response.Result) > 0 {
		if err := json.Unmarshal(response.Result, result); err != nil {
			return err
		}
	}
	return nil
}

func (r *Remote) helperError(err error) error {
	detail := strings.TrimSpace(r.stderr.String())
	if detail != "" {
		return fmt.Errorf("特权后端不可用: %s", detail)
	}
	return fmt.Errorf("特权后端不可用（授权取消或进程退出）: %w", err)
}

func (r *Remote) Close() error {
	_ = r.stdin.Close()
	if r.cmd != nil && r.cmd.Process != nil {
		_ = r.cmd.Wait()
	}
	return nil
}

func (r *Remote) Status() (out ServiceStatus) {
	_ = r.call("status", nil, &out)
	return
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
	_ = r.call("nodes.list", nil, &out)
	return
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

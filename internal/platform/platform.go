package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type ServiceState struct {
	Name    string `json:"name"`
	Load    string `json:"load"`
	Active  string `json:"active"`
	Enabled string `json:"enabled"`
	OK      bool   `json:"ok"`
}

func Label() string {
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("systemctl"); err == nil {
			return "Linux"
		}
		return "Linux (no systemd)"
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	default:
		return runtime.GOOS
	}
}

func HasCommand(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func CommandVersion(name string, args ...string) string {
	if !HasCommand(name) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(out))
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	return line
}

func SystemctlShow(service string) ServiceState {
	state := ServiceState{Name: service}
	if runtime.GOOS != "linux" || !HasCommand("systemctl") {
		return state
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", "show", service,
		"-p", "LoadState", "-p", "ActiveState", "-p", "UnitFileState")
	out, err := cmd.Output()
	if err != nil {
		return state
	}
	for _, line := range strings.Split(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "LoadState":
			state.Load = value
		case "ActiveState":
			state.Active = value
		case "UnitFileState":
			state.Enabled = value
		}
	}
	state.OK = state.Load == "loaded" && state.Active == "active"
	return state
}

func Systemctl(action, service string) error {
	if runtime.GOOS != "linux" || !HasCommand("systemctl") {
		return errors.New("systemd is not available on this platform")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", action, service)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s %s: %s", action, service, strings.TrimSpace(string(out)))
	}
	return nil
}

func RunCheck(engine, configPath string) (string, error) {
	if !HasCommand(engine) {
		return "", fmt.Errorf("%s is not installed", engine)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	cmd = exec.CommandContext(ctx, engine, "check", "-c", configPath)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(buf.String()), fmt.Errorf("%s check failed: %w", engine, err)
	}
	return strings.TrimSpace(buf.String()), nil
}

func DetectEngine(preferred string) string {
	if preferred != "" && HasCommand(preferred) {
		return preferred
	}
	for _, candidate := range []string{
		os.Getenv("CAUSEWAY_SINGBOX"),
		"/usr/lib/causeway/bin/sing-box",
		"/usr/bin/sing-box",
		"/usr/local/bin/sing-box",
	} {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate
		}
	}
	if HasCommand("sing-box") {
		return "sing-box"
	}
	return ""
}

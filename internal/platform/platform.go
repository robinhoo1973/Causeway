package platform

import (
	"context"
	"errors"
	"fmt"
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

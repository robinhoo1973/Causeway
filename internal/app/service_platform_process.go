//go:build !linux

package app

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/robinhoo1973/causeway/internal/platform"
)

type dataPlanePID struct {
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"started_at"`
	Runtime   string    `json:"runtime"`
}

func (s *Service) pidPath() string       { return s.Store.Paths.State("dataplane.pid") }
func (s *Service) logPath() string       { return s.Store.Paths.State("dataplane.log") }
func (s *Service) daemonPIDPath() string { return s.Store.Paths.State("causewayd.pid") }

func (s *Service) readPID(path string) (dataPlanePID, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return dataPlanePID{}, false
	}
	var record dataPlanePID
	if json.Unmarshal(data, &record) != nil || record.PID <= 0 {
		return dataPlanePID{}, false
	}
	return record, true
}

func (s *Service) processState(name, path string) platform.ServiceState {
	state := platform.ServiceState{Name: name, Load: "loaded", Enabled: "manual", Active: "inactive"}
	if record, ok := s.readPID(path); ok && platform.ProcessAlive(record.PID) {
		state.Active = "active"
		state.OK = true
	}
	return state
}

func (s *Service) serviceStates() []platform.ServiceState {
	return []platform.ServiceState{
		s.processState("causeway.service", s.pidPath()),
		s.processState("causewayd.service", s.daemonPIDPath()),
	}
}

func (s *Service) daemonState() platform.ServiceState {
	return s.processState("causewayd.service", s.daemonPIDPath())
}

func (s *Service) dataPlaneState() platform.ServiceState {
	return s.processState("causeway.service", s.pidPath())
}

// restartDataPlane restarts the process with the runtime config that the
// caller has just published (publishRuntime).
func (s *Service) restartDataPlane() error {
	_ = s.stopDataPlane()
	if err := s.startDataPlane(); err != nil {
		return err
	}
	return s.startDaemon()
}

func (s *Service) startDataPlane() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	runtimePath := s.Store.Paths.Runtime("config.json")
	if _, err := os.Stat(runtimePath); err != nil {
		return fmt.Errorf("运行配置不存在: %w", err)
	}
	if err := os.MkdirAll(s.Store.Paths.StateDir, 0o750); err != nil {
		return err
	}
	logFile, err := os.OpenFile(s.logPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd := exec.Command(exe, "dataplane")
	cmd.Dir = s.Store.Paths.StateDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	platform.PrepareDetached(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	record := dataPlanePID{PID: cmd.Process.Pid, StartedAt: time.Now(), Runtime: runtimePath}
	data, _ := json.MarshalIndent(record, "", "  ")
	if err := os.WriteFile(s.pidPath(), append(data, '\n'), 0o600); err != nil {
		_ = cmd.Process.Kill()
		return err
	}
	// Give sing-box time to either listen on the mixed port or exit with a
	// configuration/TUN error. Report the log tail instead of leaving a dead
	// service that looks active.
	for i := 0; i < 60; i++ {
		if !platform.ProcessAlive(cmd.Process.Pid) {
			_ = os.Remove(s.pidPath())
			return fmt.Errorf("数据面启动失败: %s", s.logTail(8))
		}
		conn, err := net.DialTimeout("tcp", "127.0.0.1:2080", 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil
}

func (s *Service) restartDaemon() error {
	s.stopPID(s.daemonPIDPath())
	return s.startDaemon()
}

func (s *Service) stopPID(path string) {
	record, ok := s.readPID(path)
	if !ok {
		_ = os.Remove(path)
		return
	}
	if platform.ProcessAlive(record.PID) {
		if process, err := os.FindProcess(record.PID); err == nil {
			_ = process.Kill()
		}
	}
	for i := 0; i < 25 && platform.ProcessAlive(record.PID); i++ {
		time.Sleep(200 * time.Millisecond)
	}
	_ = os.Remove(path)
}

// stopDataPlane stops only the data plane. It is also reached from the
// daemon's own reconcile path, so it must never kill causewayd.
func (s *Service) stopDataPlane() error {
	s.stopPID(s.pidPath())
	return nil
}

// stopServices is the user-facing stop: data plane and daemon.
func (s *Service) stopServices() error {
	s.stopPID(s.pidPath())
	s.stopPID(s.daemonPIDPath())
	return nil
}

func (s *Service) startDaemon() error {
	if state := s.daemonState(); state.OK {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Store.Paths.StateDir, 0o750); err != nil {
		return err
	}
	logFile, err := os.OpenFile(s.Store.Paths.State("causewayd.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd := exec.Command(exe, "daemon")
	cmd.Dir = s.Store.Paths.StateDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	platform.PrepareDetached(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	record := dataPlanePID{PID: cmd.Process.Pid, StartedAt: time.Now(), Runtime: "daemon"}
	data, _ := json.MarshalIndent(record, "", "  ")
	return os.WriteFile(s.daemonPIDPath(), append(data, '\n'), 0o600)
}

func (s *Service) logTail(lines int) string {
	data, err := os.ReadFile(s.logPath())
	if err != nil {
		return ""
	}
	all := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n")
}

func (s *Service) dataPlaneLogs(lines int) (string, error) {
	if lines <= 0 {
		lines = 80
	}
	text := s.logTail(lines)
	if text == "" {
		return "暂无数据面日志", nil
	}
	return text, nil
}

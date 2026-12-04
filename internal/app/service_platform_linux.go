//go:build linux

package app

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"time"

	"github.com/robinhoo1973/causeway/internal/platform"
)

func (s *Service) serviceStates() []platform.ServiceState {
	return []platform.ServiceState{
		platform.SystemctlShow("causeway.service"),
		platform.SystemctlShow("causewayd.service"),
	}
}

func (s *Service) dataPlaneState() platform.ServiceState {
	return platform.SystemctlShow("causeway.service")
}

func (s *Service) restartDataPlane() error {
	state := platform.SystemctlShow("causeway.service")
	if state.Load != "loaded" {
		return fmt.Errorf("causeway.service 未安装或无法查询（LoadState=%q），运行配置已写入但未生效；请先安装 deb 包或运行 sudo scripts/install.sh 安装 systemd 单元", state.Load)
	}
	return platform.Systemctl("restart", "causeway.service")
}

func (s *Service) stopDataPlane() error {
	return platform.Systemctl("stop", "causeway.service")
}

// stopServices stops the data plane only; causewayd keeps watching so that it
// can bring the network back when the user applies again.
func (s *Service) stopServices() error {
	return s.stopDataPlane()
}

func (s *Service) restartDaemon() error {
	return platform.Systemctl("restart", "causewayd.service")
}

func (s *Service) dataPlaneLogs(lines int) (string, error) {
	if lines <= 0 {
		lines = 80
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "journalctl", "-u", "causeway.service", "-n", strconv.Itoa(lines), "--no-pager")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return "", err
	}
	return string(out), nil
}

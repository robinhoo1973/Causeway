package app

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/core"
)

// Sections that decide what the data plane runs. A section whose saved
// revision differs from the deployed one is reported as pending.
var applySections = []string{"node", "upstream", "split", "bridge", "dns", "lan", "sources"}

// Sections that SaveSection can replace with an optimistic revision check.
var editSections = []string{"upstream", "split", "bridge", "dns", "lan", "sources"}

// SectionLabel names a pending section key for display.
func SectionLabel(section string) string {
	switch section {
	case "node":
		return "节点"
	case "upstream":
		return "上游代理"
	case "split":
		return "分流规则"
	case "bridge":
		return "网络策略"
	case "dns":
		return "DNS"
	case "lan":
		return "LAN 网关"
	case "sources":
		return "规则源"
	case "network":
		return "网络模式"
	}
	return section
}

// deployRecord (state/deploy.json) describes the runtime config that was last
// published: which config revisions and network mode it was rendered from.
type deployRecord struct {
	AppliedAt time.Time         `json:"applied_at"`
	Mode      core.NetworkMode  `json:"mode"`
	Revisions map[string]string `json:"revisions"`
	Runtime   string            `json:"runtime_sha256"`
	// Warning is set when a start had to fall back to the last good runtime
	// because the saved config failed the engine check.
	Warning   string    `json:"warning,omitempty"`
	WarningAt time.Time `json:"warning_at,omitzero"`
}

// PublishResult reports what publishRuntime did.
type PublishResult struct {
	Path    string `json:"path"`
	Changed bool   `json:"changed"`
	// Fallback is true when the saved config failed the engine check and the
	// last good runtime config was kept instead. Warning explains why.
	Fallback bool   `json:"fallback,omitempty"`
	Warning  string `json:"warning,omitempty"`
}

func (s *Service) deployRecordPath() string { return s.Store.Paths.State("deploy.json") }
func (s *Service) lastGoodPath() string     { return s.Store.Paths.State("runtime-last-good.json") }

func (s *Service) readDeployRecord() (deployRecord, bool) {
	var record deployRecord
	data, err := os.ReadFile(s.deployRecordPath())
	if err != nil || json.Unmarshal(data, &record) != nil {
		return deployRecord{}, false
	}
	return record, true
}

func (s *Service) writeDeployRecord(record deployRecord) error {
	if err := s.Store.Paths.EnsureState(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return config.AtomicWrite(s.deployRecordPath(), append(data, '\n'), 0o600)
}

// deployLock serializes operations that publish the runtime or start/stop
// the data plane across the helper, the CLI and causewayd. systemd hooks run
// inside such an operation (ExecStartPre=causeway runtime during a restart)
// and therefore never take it.
func (s *Service) deployLock(wait bool) (func(), error) {
	if err := s.Store.Paths.EnsureState(); err != nil {
		return nil, err
	}
	path := s.Store.Paths.State("deploy.lock")
	if wait {
		return config.LockPath(path)
	}
	unlock, err := config.TryLockPath(path)
	if errors.Is(err, config.ErrLocked) {
		return nil, &Error{Code: CodeBusy, Message: "另一个应用/重启操作正在进行，请稍后再试"}
	}
	return unlock, err
}

// publishRuntime renders the runtime config from the saved config and the
// current network mode, checks it with the embedded engine and writes it only
// when it changed. The config lock is held throughout, so no save can land
// between rendering and recording what was deployed. With fallback, a config
// that fails the check keeps (or restores) the last good runtime instead of
// failing, which keeps a service start from looping on a bad save.
func (s *Service) publishRuntime(fallback bool) (PublishResult, error) {
	result := PublishResult{Path: s.Store.Paths.Runtime("config.json")}
	unlock, err := s.Store.Lock()
	if err != nil {
		return result, err
	}
	defer unlock()
	s.mu.Lock()
	syncErr := s.syncLocked(true)
	cfg := cloneConfig(s.cfg)
	s.mu.Unlock()
	mode := s.NetworkMode()

	var data []byte
	if syncErr != nil {
		err = &Error{Code: CodePrecondition, Message: "配置文件不可读，已拒绝生成运行配置：" + syncErr.Error()}
	} else if data, err = core.MarshalRuntimeConfig(cfg, s.runtimeOptions(mode)); err == nil {
		data = append(data, '\n')
		if checkErr := engineCheck(data); checkErr != nil {
			err = fmt.Errorf("引擎预检失败：%w", checkErr)
		}
	}
	if err != nil {
		if !fallback {
			return result, err
		}
		good, readErr := os.ReadFile(s.lastGoodPath())
		if readErr != nil {
			return result, fmt.Errorf("%w；没有可沿用的上一份运行配置", err)
		}
		changed, writeErr := s.writeRuntimeIfChanged(good)
		if writeErr != nil {
			return result, writeErr
		}
		result.Changed, result.Fallback = changed, true
		result.Warning = "已保存的配置未通过引擎检查，本次启动沿用上一份可用的运行配置：" + err.Error()
		record, _ := s.readDeployRecord()
		record.Warning, record.WarningAt = result.Warning, time.Now()
		_ = s.writeDeployRecord(record)
		return result, nil
	}
	changed, err := s.writeRuntimeIfChanged(data)
	if err != nil {
		return result, err
	}
	result.Changed = changed
	if err := s.Store.Paths.EnsureState(); err == nil {
		if current, readErr := os.ReadFile(s.lastGoodPath()); readErr != nil || !bytes.Equal(current, data) {
			_ = config.AtomicWrite(s.lastGoodPath(), data, 0o600)
		}
	}
	sum := sha256.Sum256(data)
	record := deployRecord{AppliedAt: time.Now(), Mode: mode, Revisions: s.revisions(cfg, applySections, applyProjection), Runtime: hex.EncodeToString(sum[:])}
	if previous, ok := s.readDeployRecord(); ok && previous.Runtime == record.Runtime && previous.Mode == record.Mode && maps2Equal(previous.Revisions, record.Revisions) && previous.Warning == "" {
		return result, nil
	}
	return result, s.writeDeployRecord(record)
}

// engineCheck is checkRuntimeData; tests replace it.
var engineCheck = checkRuntimeData

func (s *Service) writeRuntimeIfChanged(data []byte) (bool, error) {
	path := s.Store.Paths.Runtime("config.json")
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, data) {
		return false, nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if _, err := s.Store.WriteRuntime("config.json", data); err != nil {
		return false, err
	}
	return true, nil
}

// DeployRuntime is the service start hook (ExecStartPre=causeway runtime):
// it publishes the checked runtime and falls back to the last good one when
// the saved config fails the engine check.
func (s *Service) DeployRuntime() (PublishResult, error) {
	return s.publishRuntime(true)
}

// deployState summarises the deploy record for Status.
type deployState struct {
	AppliedAt   string
	RunningMode core.NetworkMode
	Pending     []string
	Warning     string
}

func (s *Service) deployState(cfg *core.Config, mode core.NetworkMode) deployState {
	record, ok := s.readDeployRecord()
	if !ok {
		return deployState{}
	}
	state := deployState{AppliedAt: record.AppliedAt.Format(time.RFC3339), RunningMode: record.Mode, Warning: record.Warning}
	current := s.revisions(cfg, applySections, applyProjection)
	for _, section := range applySections {
		if record.Revisions[section] != current[section] {
			state.Pending = append(state.Pending, section)
		}
	}
	if record.Mode.Valid() && mode != record.Mode {
		state.Pending = append(state.Pending, "network")
	}
	return state
}

// applyProjection is the part of a section that the runtime config uses.
func applyProjection(cfg *core.Config, section string) any {
	switch section {
	case "node":
		return cfg.Node
	case "upstream":
		return cfg.Upstream
	case "split":
		return cfg.Split
	case "bridge":
		return cfg.Bridge.Policies
	case "dns":
		return cfg.DNS
	case "lan":
		return cfg.LANGateway
	case "sources":
		var enabled []string
		for _, source := range cfg.Sources.Sources {
			if source.Enabled && !slices.Contains(enabled, string(source.Category)) {
				enabled = append(enabled, string(source.Category))
			}
		}
		slices.Sort(enabled)
		return enabled
	}
	return nil
}

// editProjection is the editable part of a section, used for optimistic
// concurrency. Rule-source download statistics are excluded so a finished
// refresh does not invalidate an open editor.
func editProjection(cfg *core.Config, section string) any {
	switch section {
	case "bridge":
		return cfg.Bridge
	case "sources":
		sources := cfg.Sources
		sources.Sources = make([]core.Source, len(cfg.Sources.Sources))
		for i, source := range cfg.Sources.Sources {
			sources.Sources[i] = core.Source{Category: source.Category, Name: source.Name, URL: source.URL, Enabled: source.Enabled}
		}
		return sources
	}
	return applyProjection(cfg, section)
}

// revisions returns opaque per-section revisions. They are keyed HMACs so a
// revision of a section that holds a password cannot be brute-forced by the
// unprivileged UI processes that see it.
func (s *Service) revisions(cfg *core.Config, sections []string, project func(*core.Config, string) any) map[string]string {
	key := s.revisionKey()
	out := make(map[string]string, len(sections))
	for _, section := range sections {
		data, _ := json.Marshal(project(cfg, section))
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(section))
		mac.Write([]byte{0})
		mac.Write(data)
		out[section] = hex.EncodeToString(mac.Sum(nil))[:16]
	}
	return out
}

var (
	processRevisionKey     []byte
	processRevisionKeyOnce sync.Once
)

func (s *Service) revisionKey() []byte {
	path := s.Store.Paths.State("revision.key")
	if key, err := os.ReadFile(path); err == nil && len(key) == 32 {
		return key
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err == nil && s.Store.Paths.EnsureState() == nil {
		if f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
			_, writeErr := f.Write(key)
			if closeErr := f.Close(); writeErr == nil && closeErr == nil {
				return key
			}
			_ = os.Remove(path)
		} else if existing, readErr := os.ReadFile(path); readErr == nil && len(existing) == 32 {
			return existing
		}
	}
	// The state directory is not writable: revisions are then only stable
	// within this process, which still detects conflicts between editors.
	processRevisionKeyOnce.Do(func() {
		processRevisionKey = make([]byte, 32)
		_, _ = rand.Read(processRevisionKey)
	})
	return processRevisionKey
}

func maps2Equal(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

// checkRevision rejects a save whose base revision is stale. An empty rev
// skips the check (last write wins), which keeps older clients working.
func (s *Service) checkRevision(cfg *core.Config, section, rev string) error {
	if rev == "" {
		return nil
	}
	if current := s.revisions(cfg, []string{section}, editProjection)[section]; current != rev {
		return &Error{Code: CodeConflict, Field: section, Message: "该配置已在其他地方被修改，请刷新后重新编辑"}
	}
	return nil
}

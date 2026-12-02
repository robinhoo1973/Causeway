package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/robinhoo1973/causeway/internal/core"
)

type Paths struct {
	ConfigDir  string
	StateDir   string
	RuntimeDir string
	SocketPath string
}

func DefaultPaths() Paths {
	defaultConfig, defaultState, defaultRuntime := defaultDirs()
	configDir := envOr("CAUSEWAY_CONFIG_DIR", defaultConfig)
	stateDir := envOr("CAUSEWAY_STATE_DIR", defaultState)
	runtimeDir := envOr("CAUSEWAY_RUNTIME_DIR", defaultRuntime)
	return Paths{
		ConfigDir:  configDir,
		StateDir:   stateDir,
		RuntimeDir: runtimeDir,
		SocketPath: filepath.Join(runtimeDir, "control.sock"),
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func (p Paths) ConfigFile() string         { return filepath.Join(p.ConfigDir, "config.json") }
func (p Paths) Runtime(name string) string { return filepath.Join(p.RuntimeDir, name) }
func (p Paths) State(name string) string   { return filepath.Join(p.StateDir, name) }

func (p Paths) Ensure() error {
	return p.EnsureConfig()
}

func (p Paths) EnsureConfig() error {
	for _, dir := range []string{p.ConfigDir, p.StateDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

func (p Paths) EnsureRuntime() error {
	if err := os.MkdirAll(p.RuntimeDir, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", p.RuntimeDir, err)
	}
	return nil
}

type Store struct {
	Paths Paths
}

func New() *Store {
	return &Store{Paths: DefaultPaths()}
}

func (s *Store) Load() (*core.Config, error) {
	cfg := core.DefaultConfig()
	data, err := os.ReadFile(s.Paths.ConfigFile())
	if errors.Is(err, os.ErrNotExist) {
		return &cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	cfg.Normalize()
	return &cfg, nil
}

func (s *Store) Save(cfg *core.Config) error {
	if err := s.Paths.EnsureConfig(); err != nil {
		return err
	}
	cfg.Normalize()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	data = append(data, '\n')
	return AtomicWrite(s.Paths.ConfigFile(), data, 0o600)
}

func (s *Store) WriteRuntime(name string, data []byte) (string, error) {
	if err := s.Paths.EnsureRuntime(); err != nil {
		return "", err
	}
	path := s.Paths.Runtime(name)
	if err := AtomicWrite(path, data, 0o640); err != nil {
		return "", err
	}
	return path, nil
}

func (s *Store) Backup(reason string) (string, error) {
	src := s.Paths.ConfigFile()
	data, err := os.ReadFile(src)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	dir := filepath.Join(s.Paths.StateDir, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("config-%s-%s.json", time.Now().Format("20060102-150405"), sanitize(reason))
	path := filepath.Join(dir, name)
	if err := AtomicWrite(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func AtomicWrite(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func sanitize(value string) string {
	out := make([]rune, 0, len(value))
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			out = append(out, r)
		default:
			out = append(out, '_')
		}
	}
	if len(out) == 0 {
		return "manual"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return string(out)
}

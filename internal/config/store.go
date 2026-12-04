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
		if err := secureDir(dir); err != nil {
			return err
		}
	}
	return nil
}

func (p Paths) EnsureState() error {
	if err := os.MkdirAll(p.StateDir, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", p.StateDir, err)
	}
	return secureDir(p.StateDir)
}

func (p Paths) EnsureRuntime() error {
	if err := os.MkdirAll(p.RuntimeDir, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", p.RuntimeDir, err)
	}
	return secureDir(p.RuntimeDir)
}

type Store struct {
	Paths Paths
}

func New() *Store {
	return &Store{Paths: DefaultPaths()}
}

func (s *Store) Load() (*core.Config, error) {
	data, err := s.ReadRaw()
	if err != nil {
		return nil, err
	}
	return Decode(data)
}

// ReadRaw returns the config file bytes, or nil when the file does not exist.
func (s *Store) ReadRaw() ([]byte, error) {
	data, err := os.ReadFile(s.Paths.ConfigFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return data, nil
}

// Decode parses config bytes on top of the defaults. A nil slice means the
// file does not exist and yields the default configuration.
func Decode(data []byte) (*core.Config, error) {
	cfg := core.DefaultConfig()
	if data == nil {
		return &cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	cfg.Normalize()
	return &cfg, nil
}

// Encode normalizes cfg in place and returns the bytes Save would write.
func Encode(cfg *core.Config) ([]byte, error) {
	cfg.Normalize()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}
	return append(data, '\n'), nil
}

func (s *Store) Save(cfg *core.Config) error {
	data, err := Encode(cfg)
	if err != nil {
		return err
	}
	return s.WriteConfig(data)
}

// WriteConfig atomically replaces the config file with already encoded bytes.
func (s *Store) WriteConfig(data []byte) error {
	if err := s.Paths.EnsureConfig(); err != nil {
		return err
	}
	return AtomicWrite(s.Paths.ConfigFile(), data, 0o600)
}

// Lock takes an exclusive advisory lock that serializes read-modify-write
// cycles of config.json across processes (GUI helper, daemon, CLI). The lock
// lives on a separate, never-renamed file because AtomicWrite replaces
// config.json. Only local filesystems are supported.
func (s *Store) Lock() (func(), error) {
	if err := s.Paths.EnsureConfig(); err != nil {
		return nil, err
	}
	return LockPath(filepath.Join(s.Paths.ConfigDir, "config.lock"))
}

// ErrLocked is returned by TryLockPath when another process holds the lock.
var ErrLocked = errors.New("lock is held by another operation")

// LockPath takes an exclusive cross-process lock on path, waiting for it.
// The lock file is never replaced, so it stays valid across atomic renames
// of the files it protects.
func LockPath(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock %s: %w", filepath.Base(path), err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock %s: %w", filepath.Base(path), err)
	}
	return func() {
		_ = unlockFile(f)
		_ = f.Close()
	}, nil
}

// TryLockPath is LockPath without waiting; it returns ErrLocked when busy.
func TryLockPath(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock %s: %w", filepath.Base(path), err)
	}
	held, err := tryLockFile(f)
	if held || err != nil {
		_ = f.Close()
		if held {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("lock %s: %w", filepath.Base(path), err)
	}
	return func() {
		_ = unlockFile(f)
		_ = f.Close()
	}, nil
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

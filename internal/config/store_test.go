package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLockSerializesWriters(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CAUSEWAY_CONFIG_DIR", filepath.Join(dir, "config"))
	t.Setenv("CAUSEWAY_STATE_DIR", filepath.Join(dir, "state"))
	t.Setenv("CAUSEWAY_RUNTIME_DIR", filepath.Join(dir, "run"))
	first, second := New(), New()
	unlock, err := first.Lock()
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan func(), 1)
	go func() {
		unlockSecond, err := second.Lock()
		if err != nil {
			t.Error(err)
			close(acquired)
			return
		}
		acquired <- unlockSecond
	}()
	select {
	case <-acquired:
		t.Fatal("second lock acquired while the first was held")
	case <-time.After(150 * time.Millisecond):
	}
	unlock()
	select {
	case unlockSecond := <-acquired:
		if unlockSecond != nil {
			unlockSecond()
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second lock not acquired after unlock")
	}
}

func TestDecodeRejectsCorruptAndDefaultsMissing(t *testing.T) {
	cfg, err := Decode(nil)
	if err != nil || cfg.DNS.Mode != "hijack" {
		t.Fatalf("missing file: %#v %v", cfg, err)
	}
	if _, err := Decode([]byte("{broken")); err == nil {
		t.Fatal("corrupt config decoded")
	}
}

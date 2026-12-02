//go:build windows

package config

import (
	"os"
	"path/filepath"
)

func defaultDirs() (string, string, string) {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	root := filepath.Join(base, "Causeway")
	return filepath.Join(root, "config"), filepath.Join(root, "state"), filepath.Join(root, "run")
}

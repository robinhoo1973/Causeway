//go:build windows

package platform

import (
	"os"
	"path/filepath"
)

func extraEnginePaths() []string {
	var out []string
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(exe), "sing-box.exe"))
	}
	if base := os.Getenv("ProgramFiles"); base != "" {
		out = append(out, filepath.Join(base, "Causeway", "sing-box.exe"))
		out = append(out, filepath.Join(base, "sing-box", "sing-box.exe"))
	}
	return out
}

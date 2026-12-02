//go:build darwin

package platform

import (
	"os"
	"path/filepath"
)

func extraEnginePaths() []string {
	var out []string
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(exe), "sing-box"))
	}
	return append(out,
		"/usr/local/libexec/causeway/sing-box",
		"/usr/local/bin/sing-box",
		"/opt/homebrew/bin/sing-box",
	)
}

//go:build linux

package platform

func extraEnginePaths() []string {
	return []string{"/usr/lib/causeway/bin/sing-box", "/usr/bin/sing-box", "/usr/local/bin/sing-box"}
}

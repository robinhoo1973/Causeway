//go:build linux

package config

func defaultDirs() (string, string, string) {
	return "/etc/causeway", "/var/lib/causeway", "/run/causeway"
}

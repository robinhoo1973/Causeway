//go:build darwin

package config

func defaultDirs() (string, string, string) {
	return "/usr/local/etc/causeway", "/usr/local/var/lib/causeway", "/var/run/causeway"
}

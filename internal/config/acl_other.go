//go:build !windows

package config

// secureDir is a no-op on Unix, where directories are created with 0750/0700
// by the privileged process.
func secureDir(string) error { return nil }

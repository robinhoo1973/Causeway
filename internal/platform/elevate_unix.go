//go:build !windows

package platform

// RelaunchElevated is only needed on Windows. Unix uses sudo -A/pkexec.
func RelaunchElevated([]string) (bool, error) { return false, nil }

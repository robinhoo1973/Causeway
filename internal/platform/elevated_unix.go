//go:build !windows

package platform

import "os"

func IsElevated() bool { return os.Geteuid() == 0 }

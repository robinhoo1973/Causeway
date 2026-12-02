//go:build windows

package platform

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	shell32          = syscall.NewLazyDLL("shell32.dll")
	procShellExecute = shell32.NewProc("ShellExecuteW")
)

const swShowNormal = 1

// RelaunchElevated starts a UAC-elevated copy of this executable. The
// original process must exit after started == true.
func RelaunchElevated(args []string) (bool, error) {
	if IsElevated() {
		return false, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, syscall.EscapeArg(arg))
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	params, _ := syscall.UTF16PtrFromString(strings.Join(quoted, " "))
	cwd, _ := os.Getwd()
	dir, _ := syscall.UTF16PtrFromString(cwd)
	result, _, callErr := procShellExecute.Call(
		0,
		uintptr(unsafePointer(verb)),
		uintptr(unsafePointer(file)),
		uintptr(unsafePointer(params)),
		uintptr(unsafePointer(dir)),
		swShowNormal,
	)
	if result <= 32 {
		if result == 5 || result == 1223 {
			return false, fmt.Errorf("UAC 授权已取消")
		}
		return false, fmt.Errorf("UAC 提权失败: %v", callErr)
	}
	return true, nil
}

func unsafePointer[T any](v *T) unsafe.Pointer { return unsafe.Pointer(v) }

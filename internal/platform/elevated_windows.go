//go:build windows

package platform

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func IsElevated() bool {
	token := windows.GetCurrentProcessToken()
	var elevated int32
	var returned uint32
	err := windows.GetTokenInformation(token, windows.TokenElevation,
		(*byte)(unsafe.Pointer(&elevated)), uint32(unsafe.Sizeof(elevated)), &returned)
	return err == nil && elevated != 0
}

//go:build windows

package config

import (
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// protectedDirSDDL owns the directory by Administrators and grants full
// control to SYSTEM and Administrators only, without inheriting the
// ProgramData ACL that lets standard users create and own files.
const protectedDirSDDL = "O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

var securedDirs sync.Map

func secureDir(dir string) error {
	if _, done := securedDirs.Load(dir); done || !processElevated() {
		return nil
	}
	sd, err := windows.SecurityDescriptorFromString(protectedDirSDDL)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	info := windows.SECURITY_INFORMATION(windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, info, owner, nil, dacl, nil); err != nil {
		return fmt.Errorf("限制 %s 的访问权限失败: %w", dir, err)
	}
	securedDirs.Store(dir, true)
	return nil
}

func processElevated() bool {
	token := windows.GetCurrentProcessToken()
	var elevated uint32
	var returned uint32
	err := windows.GetTokenInformation(token, windows.TokenElevation,
		(*byte)(unsafe.Pointer(&elevated)), uint32(unsafe.Sizeof(elevated)), &returned)
	return err == nil && elevated != 0
}

package onepassword

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// detached keeps Ctrl-C from reaching the helper directly.
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

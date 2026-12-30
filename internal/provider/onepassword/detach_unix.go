//go:build unix

package onepassword

import "syscall"

// detached keeps Ctrl-C from reaching the helper directly.
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

//go:build !windows

package bridge

import "syscall"

// detachedAttrs returns SysProcAttr for a fully detached child process.
func detachedAttrs() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

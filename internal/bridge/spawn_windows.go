//go:build windows

package bridge

import "syscall"

// Windows process creation flags (the syscall package doesn't export them).
const (
	detachedProcess       = 0x00000008
	createNewProcessGroup = 0x00000200
)

// detachedAttrs returns SysProcAttr for a fully detached child process
// (no console, own process group).
func detachedAttrs() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: detachedProcess | createNewProcessGroup,
	}
}

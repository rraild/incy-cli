//go:build windows

package cli

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// guiRunning reports whether INCY Desktop (or its worker) is currently running.
// The desktop app keeps incy.db open, so a CLI refresh must wait until it exits.
func guiRunning() bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		name := strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))
		if name == "incy.exe" || name == "incy-worker.exe" {
			return true
		}
	}
	return false
}

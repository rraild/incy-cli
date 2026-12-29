//go:build linux || darwin

package cli

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// Query executable names only. Process arguments can contain subscriptions.
// Refuse a live refresh if ps is missing or enumeration failed.
func guiRunning() bool {
	out, err := exec.Command("/bin/ps", "-Aww", "-o", "comm=").Output()
	return err != nil || desktopInProcessList(string(out))
}

func desktopInProcessList(list string) bool {
	if strings.TrimSpace(list) == "" {
		return true
	}
	for line := range strings.SplitSeq(list, "\n") {
		switch strings.ToLower(filepath.Base(strings.TrimSpace(line))) {
		case "incy", "incy-worker", "incy desktop":
			return true
		}
	}
	return false
}

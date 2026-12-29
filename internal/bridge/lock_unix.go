//go:build linux || darwin

package bridge

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func lockDaemon() (func(), error) {
	dir, err := StateDir()
	if err != nil {
		return nil, err
	}
	// Keep the inode between runs: unlinking it could admit two owners.
	f, err := os.OpenFile(filepath.Join(dir, "daemon.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock CLI daemon (already running?): %w", err)
	}
	return func() { _ = f.Close() }, nil
}

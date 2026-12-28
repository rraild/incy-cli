//go:build !windows

package bridge

import (
	"os"
	"os/signal"
	"syscall"
)

// signalNotify wires SIGTERM/SIGINT into ch.
func signalNotify(ch chan os.Signal) {
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT)
}

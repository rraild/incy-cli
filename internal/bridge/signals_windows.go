//go:build windows

package bridge

import "os"

// signalNotify wires OS signals into ch. Windows only delivers console
// ctrl events; the daemon is normally stopped via the control socket, so
// this is best-effort.
func signalNotify(ch chan os.Signal) {
	// No-op on Windows: `incy off` and process exit cover shutdown.
}

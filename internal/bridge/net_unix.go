//go:build !windows

package bridge

// InterfaceBytes is only implemented on Windows; other platforms report no
// speed counters.
func InterfaceBytes(string) (rx, tx uint64, ok bool) { return 0, 0, false }

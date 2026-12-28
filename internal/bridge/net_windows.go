//go:build windows

package bridge

import (
	"net"

	"golang.org/x/sys/windows"
)

// InterfaceBytes returns the cumulative received and transmitted byte
// counters of the named network interface, such as the CLI TUN adapter.
func InterfaceBytes(name string) (rx, tx uint64, ok bool) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return 0, 0, false
	}
	row := windows.MibIfRow2{InterfaceIndex: uint32(iface.Index)}
	if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row); err != nil {
		return 0, 0, false
	}
	return row.InOctets, row.OutOctets, true
}

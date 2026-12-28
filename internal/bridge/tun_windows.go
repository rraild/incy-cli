package bridge

import (
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func elevateDaemon(exe string, args []string) (bool, error) {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false, nil
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return false, err
	}
	params, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return false, err
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return false, err
	}
	err = windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), file, params, dir, windows.SW_HIDE)
	if err != nil {
		return false, fmt.Errorf("TUN requires administrator approval: %w", err)
	}
	return true, nil
}

func prepareTUN(lib string) error {
	if err := CheckTUN(); err != nil {
		return err
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return fmt.Errorf("TUN needs administrator rights")
	}
	if err := verifyCorePath(lib); err != nil {
		return err
	}
	return loadWintun(lib)
}

func verifyCorePath(lib string) error {
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		dir, err := windows.KnownFolderPath(id, 0)
		if err == nil && strings.EqualFold(filepath.Clean(lib), filepath.Join(dir, "INCY", "app", "resources", "bin", "incycore.dll")) {
			return nil
		}
	}
	return fmt.Errorf("TUN requires INCY installed in Program Files")
}

func loadWintun(lib string) error {
	// Keep this module loaded for the life of the daemon. The core looks
	// up wintun.dll by basename, while the CLI lives outside INCY's bin.
	_, err := windows.LoadLibraryEx(filepath.Join(filepath.Dir(lib), "wintun.dll"), 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return fmt.Errorf("load INCY wintun.dll: %w", err)
	}
	return nil
}

// Check the routes themselves. A listening SOCKS port or a stale adapter
// is not evidence that Windows is sending traffic through this tunnel.
func TUNReady() bool {
	iface, err := net.InterfaceByName(TUNName)
	if err != nil || iface.Flags&net.FlagUp == 0 {
		return false
	}
	var table *windows.MibIpForwardTable2
	if windows.GetIpForwardTable2(windows.AF_UNSPEC, &table) != nil {
		return false
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	return hasSplitRoutes(table.Rows(), uint32(iface.Index))
}

func hasSplitRoutes(rows []windows.MibIpForwardRow2, index uint32) bool {
	var v4, v6 int
	for _, row := range rows {
		p := row.DestinationPrefix
		if row.InterfaceIndex != index || p.PrefixLength != 1 {
			continue
		}
		switch p.Prefix.Family {
		case windows.AF_INET:
			v4 |= 1 << (byte(p.Prefix.Data[0]) >> 7)
		case windows.AF_INET6:
			v6 |= 1 << (byte(p.Prefix.Data[1]) >> 7)
		}
	}
	return v4 == 3 && v6 == 3
}

func waitTUN() error {
	for range 40 {
		if TUNReady() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("TUN: Windows did not install all IPv4/IPv6 routes on %s", TUNName)
}

func lockDaemon() (func(), error) {
	h, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr("Local\\INCY-CLI-Daemon"))
	if err != nil {
		if h != 0 {
			windows.CloseHandle(h)
		}
		return nil, fmt.Errorf("another CLI daemon is running or starting: %w", err)
	}
	return func() { windows.CloseHandle(h) }, nil
}

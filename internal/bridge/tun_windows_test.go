package bridge

import (
	"golang.org/x/sys/windows"
	"testing"
)

func TestSplitRoutes(t *testing.T) {
	rows := make([]windows.MibIpForwardRow2, 4)
	for i := range rows {
		rows[i].InterfaceIndex = 25
		p := &rows[i].DestinationPrefix
		p.PrefixLength = 1
		p.Prefix.Family = windows.AF_INET
		if i >= 2 {
			p.Prefix.Family = windows.AF_INET6
		}
		p.Prefix.Data[i/2] = uint32(i%2) * 128
	}
	if !hasSplitRoutes(rows, 25) || hasSplitRoutes(rows, 24) || hasSplitRoutes(rows[:3], 25) {
		t.Fatal("route validation")
	}
	rows[3].InterfaceIndex = 20
	if hasSplitRoutes(rows, 25) {
		t.Fatal("counted an unrelated route")
	}
}

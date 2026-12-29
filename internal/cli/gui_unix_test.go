//go:build linux || darwin

package cli

import "testing"

func TestDesktopProcessNames(t *testing.T) {
	for _, input := range []string{"", "  \n", "init\nincy\n", "/opt/incy/bin/incy-worker", "/Volumes/Local Disk/INCY.app/Contents/MacOS/INCY"} {
		if !desktopInProcessList(input) {
			t.Errorf("allowed refresh: %q", input)
		}
	}
	if desktopInProcessList("init\nincy-cli\nps\n") {
		t.Fatal("CLI detected as Desktop")
	}
}

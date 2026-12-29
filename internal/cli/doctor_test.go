package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMobileINCY(t *testing.T) {
	apps, userApps := t.TempDir(), t.TempDir()
	for _, tc := range []struct {
		base, subdir string
		mobile       bool
	}{
		{apps, "Contents", false},
		{userApps, "Wrapper/incy.app", true},
	} {
		dir := filepath.Join(tc.base, "INCY.app", tc.subdir)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "Info.plist"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		if got := hasMobileINCY(apps, userApps); got != tc.mobile {
			t.Fatalf("%s: mobile = %t", tc.subdir, got)
		}
	}
}

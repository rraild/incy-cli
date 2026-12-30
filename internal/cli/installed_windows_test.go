package cli

import "testing"

func TestInstalledRegistryExecutable(t *testing.T) {
	t.Setenv("TEST_APPS", `C:\Test Apps`)
	if got := registryExecutable(`"%TEST_APPS%\app.exe",-1`); got != `C:\Test Apps\app.exe` {
		t.Fatal(got)
	}
	for _, bad := range []string{`"C:\Test\editor.exe" --launch`, `C:\Test\icon.dll,1`, `C:\Test\unins001.exe`, `C:\Test\setup.exe`} {
		if registryExecutable(bad) != "" {
			t.Fatal("accepted", bad)
		}
	}
}

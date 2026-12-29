package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopPaths(t *testing.T) {
	root := t.TempDir()
	data, config := filepath.Join(root, "share"), filepath.Join(root, "config")
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CONFIG_HOME", config)
	for _, key := range []string{"INCY_DATA_DIR", "INCY_PREFS_DIR", "INCY_CORE_DIR"} {
		t.Setenv(key, "")
	}
	if err := os.MkdirAll(filepath.Join(data, "incy"), 0700); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(data, "incy-desktop", "incy.db")
	prefs := filepath.Join(config, "incy", "preferences.json")
	for _, path := range []string{db, prefs} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := desktopPaths("linux")
	if p.DBPath() != db || p.PrefsPath() != prefs {
		t.Fatalf("XDG: %+v", p)
	}
	t.Setenv("INCY_DATA_DIR", data)
	t.Setenv("INCY_PREFS_DIR", config)
	t.Setenv("INCY_CORE_DIR", root)
	for _, platform := range []string{"linux", "darwin"} {
		p = desktopPaths(platform)
		if p.DataDir != data || p.PrefsDir != config || p.CoreDir != root {
			t.Fatalf("override: %+v", p)
		}
	}
}

package paths

import (
	"os"
	"path/filepath"
)

// Desktop may create the parent directories before downloading any data.
// Select a directory by the file we actually need, even on partial installs.
func containing(name string, dirs ...string) string {
	for _, dir := range dirs {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
			return dir
		}
	}
	return dirs[0]
}

func desktopPaths(platform string) Paths {
	home, _ := os.UserHomeDir()
	var p Paths
	if platform == "darwin" {
		base := filepath.Join(home, "Library", "Application Support")
		p.DataDir = containing("incy.db", filepath.Join(base, "incy"), filepath.Join(base, "incy-desktop"), filepath.Join(home, ".incy"))
		p.PrefsDir = containing("preferences.json", p.DataDir, filepath.Join(base, "incy"), filepath.Join(base, "incy-desktop"))
		p.CoreDir = containing("libincycore.dylib",
			"/Applications/INCY.app/Contents/app/resources/bin",
			"/Applications/INCY.app/Contents/Resources/bin",
			filepath.Join(home, "Applications/INCY.app/Contents/app/resources/bin"),
			filepath.Join(home, "Library/Caches/incy/core"))
	} else {
		data := xdgDir("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
		config := xdgDir("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		p.DataDir = containing("incy.db", filepath.Join(data, "incy"), filepath.Join(data, "incy-desktop"), filepath.Join(config, "incy"))
		p.PrefsDir = containing("preferences.json", filepath.Join(config, "incy"), filepath.Join(config, "incy-desktop"), p.DataDir)
		p.CoreDir = containing("libincycore.so",
			"/opt/incy/lib/app/resources/bin", "/opt/INCY/lib/app/resources/bin",
			"/opt/incy/app/resources/bin", "/opt/INCY/app/resources/bin",
			"/usr/lib/incy/lib/app/resources/bin", "/usr/lib/incy/bin",
			filepath.Join(data, "incy/lib/app/resources/bin"), filepath.Join(data, "incy/bin"))
	}
	for key, dst := range map[string]*string{
		"INCY_DATA_DIR": &p.DataDir, "INCY_PREFS_DIR": &p.PrefsDir, "INCY_CORE_DIR": &p.CoreDir,
	} {
		if dir := os.Getenv(key); filepath.IsAbs(dir) {
			*dst = filepath.Clean(dir)
		}
	}
	return p
}

func xdgDir(key, fallback string) string {
	if dir := os.Getenv(key); filepath.IsAbs(dir) {
		return dir
	}
	return fallback
}

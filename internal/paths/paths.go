// Package paths locates INCY's files and the native core library on
// every supported platform.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Paths describes where INCY keeps its data and where the native core lives.
type Paths struct {
	// DataDir holds incy.db (+ WAL/SHM) and the cache directory.
	DataDir string
	// PrefsDir holds preferences.json.
	PrefsDir string
	// CoreDir is the directory containing the native core library
	// (incycore.dll / libincycore.dylib / libincycore.so) and geo assets.
	CoreDir string

	// CLI state directory (daemon status, logs).
	StateDir string
}

// Detect resolves all paths, tolerating missing pieces. CoreDir may be
// empty when no INCY installation was found; callers report that via
// `incy doctor`.
func Detect() Paths {
	p := Paths{}
	switch runtime.GOOS {
	case "windows":
		la, _ := os.UserConfigDir() // %APPDATA%
		ld, _ := os.UserCacheDir()  // %LOCALAPPDATA%
		p.PrefsDir = filepath.Join(la, "incy")
		p.DataDir = filepath.Join(ld, "incy")
		p.CoreDir = firstExisting(
			filepath.Join(ld, "incy", "core"),
			`C:\Program Files\INCY\app\resources\bin`,
			`C:\Program Files (x86)\INCY\app\resources\bin`,
		)
	case "darwin":
		hd, _ := os.UserHomeDir()
		ld, _ := os.UserCacheDir()
		p.PrefsDir = filepath.Join(hd, "Library", "Application Support", "incy")
		p.DataDir = firstExisting(
			filepath.Join(hd, "Library", "Application Support", "incy"),
			filepath.Join(hd, ".incy"),
		)
		p.CoreDir = firstExisting(
			"/Applications/INCY.app/Contents/app/resources/bin",
			"/Applications/INCY.app/Contents/Resources/bin",
			filepath.Join(ld, "incy", "core"),
		)
	default: // linux
		hd, _ := os.UserHomeDir()
		xdgData := os.Getenv("XDG_DATA_HOME")
		if xdgData == "" {
			xdgData = filepath.Join(hd, ".local", "share")
		}
		p.DataDir = filepath.Join(xdgData, "incy")
		p.PrefsDir = firstExisting(
			filepath.Join(hd, ".config", "incy"),
			p.DataDir,
		)
		p.CoreDir = firstExisting(
			"/opt/INCY/app/resources/bin",
			"/opt/incy/app/resources/bin",
			"/usr/lib/incy/bin",
			filepath.Join(hd, ".local", "share", "incy", "bin"),
		)
	}

	stateBase, err := os.UserCacheDir()
	if err != nil {
		stateBase = os.TempDir()
	}
	if runtime.GOOS == "windows" {
		stateBase = os.Getenv("LOCALAPPDATA")
		if stateBase == "" {
			stateBase = os.TempDir()
		}
	}
	p.StateDir = filepath.Join(stateBase, "incy-cli")
	return p
}

// DBPath returns the path to incy.db.
func (p Paths) DBPath() string { return filepath.Join(p.DataDir, "incy.db") }

// PrefsPath returns the path to preferences.json.
func (p Paths) PrefsPath() string { return filepath.Join(p.PrefsDir, "preferences.json") }

// CoreLibPath returns the native core library path inside CoreDir.
func (p Paths) CoreLibPath() string {
	name := "incycore.dll"
	switch runtime.GOOS {
	case "darwin":
		name = "libincycore.dylib"
	case "linux":
		name = "libincycore.so"
	}
	if p.CoreDir == "" {
		return ""
	}
	return filepath.Join(p.CoreDir, name)
}

// GeoDir returns the directory with geoip.dat / geosite.dat for the core.
//
// Preference order:
//  1. the app's profile-cut geo (geo_profiles/<hash>) — server configs
//     reference its custom categories (geosite:torrent, geosite:win-spy…),
//  2. the shared geo cache (geo/),
//  3. the copy bundled with the INCY installation.
func (p Paths) GeoDir() string {
	if best := newestGeoDir(filepath.Join(p.DataDir, "geo_profiles")); best != "" {
		return best
	}
	geo := filepath.Join(p.DataDir, "geo")
	if fileExists(filepath.Join(geo, "geoip.dat")) {
		return geo
	}
	if p.CoreDir != "" && fileExists(filepath.Join(p.CoreDir, "geoip.dat")) {
		return p.CoreDir
	}
	return geo
}

// newestGeoDir returns the most recently modified subdirectory of root
// that contains a geosite.dat, or "".
func newestGeoDir(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var best string
	var bestMod time.Time
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		d := filepath.Join(root, e.Name())
		if !fileExists(filepath.Join(d, "geosite.dat")) {
			continue
		}
		if info, err := os.Stat(d); err == nil && info.ModTime().After(bestMod) {
			bestMod = info.ModTime()
			best = d
		}
	}
	return best
}

func firstExisting(candidates ...string) string {
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	// Fall back to the first non-empty candidate even if missing.
	for _, c := range candidates {
		if c != "" {
			return c
		}
	}
	return ""
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

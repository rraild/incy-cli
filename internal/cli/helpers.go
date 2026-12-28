package cli

import (
	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
	"incy-cli/internal/prefs"
)

// openDB opens the INCY database (temp-copy backed).
func openDB() (*incydb.DB, error) {
	p := paths.Detect()
	db, err := incydb.Open(p.DBPath())
	if err != nil {
		return nil, err
	}
	return db, nil
}

// loadPrefs reads the app's preferences.json.
func loadPrefs() (*prefs.Prefs, error) {
	p := paths.Detect()
	return prefs.Load(p.PrefsPath())
}

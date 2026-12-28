package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"incy-cli/internal/paths"
)

// tuiStore is the CLI's own TUI state. It lives next to daemon.json in the
// state directory and never touches the app's preferences.json.
type tuiStore struct {
	Favorites []string `json:"favorites"`
}

// tuiStorePath returns the path of the TUI state file.
func tuiStorePath() string {
	return filepath.Join(paths.Detect().StateDir, "tui.json")
}

// loadFavorites reads favorite server IDs. A missing or broken file yields
// an empty set: favorites are a convenience and must never block the TUI.
func loadFavorites(path string) map[string]bool {
	set := map[string]bool{}
	if path == "" {
		return set
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return set
	}
	var st tuiStore
	if json.Unmarshal(data, &st) != nil {
		return set
	}
	for _, id := range st.Favorites {
		if id != "" {
			set[id] = true
		}
	}
	return set
}

// saveFavorites writes favorite server IDs in a stable order.
func saveFavorites(path string, set map[string]bool) error {
	if path == "" {
		return nil
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	data, err := json.MarshalIndent(tuiStore{Favorites: ids}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

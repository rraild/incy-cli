package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"

	"incy-cli/internal/paths"
)

// tuiStore is the CLI's own TUI state. It lives next to daemon.json in the
// state directory and never touches the app's preferences.json.
type tuiStore struct {
	Favorites []string `json:"favorites"`
	Language  language `json:"language,omitempty"`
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
	return saveTUIField(path, "favorites", ids)
}

// Merge with the latest settings so changing languages preserves favorites
// and vice versa, including settings written by another open menu.
func saveTUIField(path, field string, value any) error {
	data, err := os.ReadFile(path)
	fields := map[string]json.RawMessage{}
	if err == nil {
		if json.Unmarshal(data, &fields) != nil || fields == nil {
			return errors.New("invalid tui.json")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	fields[field], err = json.Marshal(value)
	if err != nil {
		return err
	}
	data, err = json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tui-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"incy-cli/internal/prefs"
)

// Key entries by the executable, never a localized label or launcher arguments.
type installedApp struct{ path, name string }
type appCatalog map[string]installedApp

func (c appCatalog) add(path, name string) {
	path, err := prefs.NormalizeApp(path)
	if err != nil || !filepath.IsAbs(path) || strings.HasSuffix(path, "/") {
		return
	}
	key := prefs.AppKey(path)
	if _, ok := c[key]; ok {
		return
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return
	}
	name = strings.TrimSpace(plainText(name))
	if name == "" {
		name = filepath.Base(path)
	}
	c[key] = installedApp{path, name}
}

func (c appCatalog) paths() []string {
	paths := make([]string, 0, len(c))
	for _, app := range c {
		paths = append(paths, app.path)
	}
	slices.SortFunc(paths, func(a, b string) int {
		na, nb := c[prefs.AppKey(a)].name, c[prefs.AppKey(b)].name
		if cmp := strings.Compare(strings.ToLower(na), strings.ToLower(nb)); cmp != 0 {
			return cmp
		}
		return strings.Compare(a, b)
	})
	return paths
}

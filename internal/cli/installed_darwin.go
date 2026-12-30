package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func installedApps(_ language) appCatalog {
	c := appCatalog{}
	roots := []string{"/Applications", "/System/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, "Applications"))
	}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.IsDir() {
				return nil
			}
			if !strings.HasSuffix(entry.Name(), ".app") {
				if strings.Count(strings.TrimPrefix(path, root), "/") >= 3 {
					return filepath.SkipDir
				}
				return nil
			}
			name := strings.TrimSuffix(entry.Name(), ".app")
			dir := filepath.Join(path, "Contents/MacOS")
			files, _ := os.ReadDir(dir)
			for _, file := range files {
				if file.Name() != name && len(files) != 1 {
					continue
				}
				if st, err := file.Info(); err == nil && st.Mode().Perm()&0111 != 0 {
					c.add(filepath.Join(dir, file.Name()), name)
				}
			}
			return filepath.SkipDir
		})
	}
	return c
}

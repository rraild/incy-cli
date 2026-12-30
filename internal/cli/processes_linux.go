package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func processPaths() ([]string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		path, err := os.Readlink(filepath.Join("/proc", entry.Name(), "exe"))
		if err == nil && !strings.HasSuffix(path, " (deleted)") {
			out = append(out, path)
		}
	}
	return out, nil
}

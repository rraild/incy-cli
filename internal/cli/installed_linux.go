package cli

import (
	"bufio"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func installedApps(lang language) appCatalog {
	home, _ := os.UserHomeDir()
	user := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(user) {
		user = filepath.Join(home, ".local/share")
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	c := appCatalog{}
	seen := map[string]bool{}
	for _, dir := range append([]string{user}, filepath.SplitList(dirs)...) {
		if !filepath.IsAbs(dir) {
			continue
		}
		root := filepath.Join(dir, "applications")
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".desktop") {
				return nil
			}
			id := strings.ReplaceAll(strings.TrimPrefix(path, root+"/"), "/", "-")
			if seen[id] {
				return nil
			}
			seen[id] = true // Hidden user entries also mask system launchers.
			if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
				return nil
			}
			exe, name := desktopEntry(path, lang)
			if exe != "" {
				c.add(exe, name)
			}
			return nil
		})
	}
	return c
}

func desktopEntry(path string, lang language) (string, string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	fields := map[string]string{}
	active := false
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if strings.HasPrefix(line, "[") {
			if active {
				break
			}
			active = line == "[Desktop Entry]"
		} else if active {
			k, v, ok := strings.Cut(line, "=")
			if ok {
				fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
	if s.Err() != nil || fields["Type"] != "Application" || fields["Hidden"] == "true" || fields["NoDisplay"] == "true" {
		return "", ""
	}
	name := fields["Name"]
	if localized := fields[lang.tr("Name[ru]", "Name[en]")]; localized != "" {
		name = localized
	}
	return desktopExecutable(fields["Exec"]), name
}

// Parse just the executable, without evaluating the command. Avoid routing
// every app using a shared launcher (shell, Flatpak, snap, etc.) directly.
func desktopExecutable(line string) string {
	token := func() string {
		line = strings.TrimSpace(line)
		var b strings.Builder
		quoted, escaped := false, false
		for i, r := range line {
			switch {
			case escaped:
				b.WriteRune(r)
				escaped = false
			case r == '\\':
				escaped = true
			case r == '"':
				quoted = !quoted
			case !quoted && (r == ' ' || r == '\t'):
				line = line[i:]
				return b.String()
			default:
				b.WriteRune(r)
			}
		}
		line = ""
		if quoted || escaped {
			return ""
		}
		return b.String()
	}
	exe := token()
	if filepath.Base(exe) == "env" {
		exe = token()
		for strings.Contains(exe, "=") || exe == "--" {
			exe = token()
		}
	}
	if exe == "" || strings.HasPrefix(exe, "-") || strings.ContainsAny(exe, "%$`") {
		return ""
	}
	path, err := exec.LookPath(exe)
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	base := filepath.Base(path)
	switch base {
	case "env", "sh", "bash", "dash", "zsh", "flatpak", "snap", "xdg-open", "wine", "wine64", "java", "node", "electron", "perl", "ruby", "pkexec":
		return ""
	}
	if strings.HasPrefix(base, "python") {
		return ""
	}
	return path
}

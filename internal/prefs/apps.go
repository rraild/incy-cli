package prefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrAppsChanged  = errors.New("Per App Proxy changed in Desktop; reopen the list")
	ErrAppInvalid   = errors.New("enter a process name or an absolute path without wildcards")
	ErrAppPath      = errors.New("enter the full path to an executable or folder")
	ErrAppMatch     = errors.New("use a full path for folders and a process name for name matching")
	ErrAppMode      = errors.New("Per App Proxy: select apps bypass or disable with apps off")
	ErrUnknownMatch = errors.New("Per App Proxy: unknown match mode")
	ErrInvalidMatch = errors.New("Per App Proxy: check name and path matching")
)

// PerApp uses Desktop's original path as the key even for a name match.
type PerApp struct {
	Enabled bool              `json:"perAppProxyEnabled"`
	Mode    string            `json:"perAppProxyMode"`
	Apps    []string          `json:"perAppProxyApps"`
	Match   map[string]string `json:"perAppProxyMatchModes"`
}

func LoadPerApp(path string) (PerApp, error) {
	var a PerApp
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	err = json.Unmarshal(data, &a)
	return a, err
}

func (a PerApp) Clone() PerApp {
	a.Apps = slices.Clone(a.Apps)
	a.Match = maps.Clone(a.Match)
	return a
}

func (a PerApp) Equal(b PerApp) bool {
	return a.Enabled == b.Enabled && a.Mode == b.Mode && slices.Equal(a.Apps, b.Apps) && maps.Equal(a.Match, b.Match)
}

// SavePerApp re-reads the file on confirmation. Preserve unrelated Desktop
// edits (including large JSON integers) and reject a stale picker selection.
func SavePerApp(path string, before, after PerApp) error {
	p, err := Load(path)
	if err != nil {
		return err
	}
	if p.raw == nil {
		return fmt.Errorf("invalid Desktop preferences")
	}
	data, err := json.Marshal(p.raw)
	if err != nil {
		return err
	}
	var current PerApp
	if err = json.Unmarshal(data, &current); err != nil {
		return err
	}
	if !current.Equal(before) {
		return ErrAppsChanged
	}
	if after.Mode == "" {
		after.Mode = "bypass"
	}
	if after.Apps == nil {
		after.Apps = []string{}
	}
	if after.Match == nil {
		after.Match = map[string]string{}
	}
	if _, err := after.Processes(); err != nil {
		return err
	}
	fields, err := json.Marshal(after)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(fields, &p.raw); err != nil {
		return err
	}
	data, err = json.MarshalIndent(p.raw, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".preferences-*")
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

// NormalizeApp accepts literal names, absolute executables and folders.
// A trailing slash denotes a directory prefix in INCY. Never broaden a
// missing or malformed path into a name or a match for the whole drive.
func NormalizeApp(s string) (string, error) {
	s = filepath.ToSlash(strings.TrimSpace(s))
	if s == "" || !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 || strings.ContainsAny(s, `*?"\`) || strings.Contains(s[len(filepath.VolumeName(s)):], ":") || strings.HasPrefix(s, "//") || s == "." || s == ".." {
		return "", ErrAppInvalid
	}
	if !strings.Contains(s, "/") && filepath.VolumeName(s) == "" {
		return s, nil
	}
	clean := filepath.Clean(s)
	if !filepath.IsAbs(s) || strings.TrimSuffix(s, "/") != filepath.ToSlash(clean) || filepath.Dir(clean) == clean {
		return "", ErrAppPath
	}
	return s, nil
}

func AppKey(s string) string {
	s = filepath.ToSlash(s)
	if runtime.GOOS == "windows" {
		return strings.ToLower(s)
	}
	return s
}

func (a PerApp) Index(app string) int {
	key := AppKey(app)
	return slices.IndexFunc(a.Apps, func(v string) bool { return AppKey(v) == key })
}

func (a *PerApp) Remove(i int) {
	delete(a.Match, a.Apps[i])
	a.Apps = slices.Delete(a.Apps, i, i+1)
}

func (a *PerApp) Add(app, mode string) error {
	s, err := NormalizeApp(app)
	if err != nil {
		return err
	}
	if mode == "" {
		mode = "name"
		if filepath.IsAbs(s) {
			mode = "path"
		}
	}
	if mode != "path" && mode != "name" || mode == "path" && !filepath.IsAbs(s) || mode == "name" && strings.HasSuffix(s, "/") {
		return ErrAppMatch
	}
	if i := a.Index(s); i >= 0 {
		s = a.Apps[i]
	} else {
		a.Apps = append(a.Apps, s)
	}
	if a.Match == nil {
		a.Match = map[string]string{}
	}
	a.Match[s] = mode
	return nil
}

func (a PerApp) Processes() ([]string, error) {
	if !a.Enabled || len(a.Apps) == 0 {
		return nil, nil
	}
	if a.Mode != "" && a.Mode != "bypass" {
		return nil, ErrAppMode
	}
	var out []string
	for _, app := range a.Apps {
		s, err := NormalizeApp(app)
		if err != nil {
			return nil, fmt.Errorf("Per App Proxy: %w", err)
		}
		mode := a.Match[app]
		if mode != "" && mode != "name" && mode != "path" {
			return nil, ErrUnknownMatch
		}
		if mode == "path" && !filepath.IsAbs(s) || mode == "name" && strings.HasSuffix(s, "/") {
			return nil, ErrInvalidMatch
		}
		name := filepath.Base(s)
		if mode == "name" {
			out = append(out, name)
		} else {
			out = append(out, s)
			// Windows Desktop used both matches for legacy executable paths.
			if runtime.GOOS == "windows" && mode == "" && filepath.IsAbs(s) && !strings.HasSuffix(s, "/") {
				out = append(out, name)
			}
		}
		if runtime.GOOS == "darwin" && !strings.HasSuffix(s, "/") {
			if bundle, _, ok := strings.Cut(s, ".app/Contents/MacOS/"); ok {
				if mode == "name" {
					out = append(out, name+" Helper")
				} else {
					out = append(out, bundle+".app/")
				}
				if name == "Safari" {
					out = append(out, "com.apple.WebKit.Networking")
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

package prefs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestPerAppSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	before, err := LoadPerApp(path)
	if err != nil {
		t.Fatal(err)
	}
	a := before.Clone()
	a.Enabled = true
	if err := a.Add("test.exe", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"desktop":{"number":9007199254740993},"selectedServerId":"unchanged"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SavePerApp(path, before, a); err != nil {
		t.Fatal(err)
	}
	if err := SavePerApp(path, before, before); err == nil {
		t.Fatal("stale picker overwrote a newer selection")
	}
	got, err := LoadPerApp(path)
	a.Mode = "bypass"
	if err != nil || !got.Equal(a) {
		t.Fatal(got, err)
	}
	p, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if val, _ := p.Get("desktop"); !strings.Contains(string(val), "9007199254740993") || p.View().SelectedServerID != "unchanged" {
		t.Fatal("unrelated preferences changed")
	}
	clone := got.Clone()
	clone.Remove(0)
	if len(clone.Match) != 0 || !got.Equal(a) {
		t.Fatal("draft modified original")
	}
	if err := SavePerApp(path, got, clone); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadPerApp(path); err != nil || got.Apps == nil || got.Match == nil || len(got.Apps) != 0 || len(got.Match) != 0 {
		t.Fatal("expected empty array and object")
	}
}

func TestPerAppProcesses(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Тест.exe")
	full := filepath.ToSlash(exe)
	a := PerApp{Enabled: true}
	if err := a.Add(exe, ""); err != nil {
		t.Fatal(err)
	}
	check := func(want ...string) {
		t.Helper()
		slices.Sort(want)
		if got, err := a.Processes(); err != nil || !slices.Equal(got, want) {
			t.Fatalf("processes: %v ; want %v, err=%v", got, want, err)
		}
	}
	check(full)
	if runtime.GOOS == "windows" && a.Index(strings.ToUpper(full)) != 0 {
		t.Fatal("case-sensitive Windows path")
	}
	delete(a.Match, full)
	if runtime.GOOS == "windows" {
		check(full, "Тест.exe")
	} else {
		check(full)
	}
	if err := a.Add(full, "name"); err != nil || len(a.Apps) != 1 {
		t.Fatal("duplicate", err)
	}
	if err := a.Add("Тест.exe", ""); err != nil {
		t.Fatal(err)
	}
	check("Тест.exe")
	if err := a.Add(dir+"/", ""); err != nil {
		t.Fatal(err)
	}
	check("Тест.exe", filepath.ToSlash(dir)+"/")
	a.Mode = "include"
	if _, err := a.Processes(); err == nil {
		t.Fatal("silently inverted include mode")
	}
	a.Enabled = false
	check()
	if runtime.GOOS == "darwin" {
		a = PerApp{Enabled: true}
		const safari = "/Applications/Safari.app/Contents/MacOS/Safari"
		if err := a.Add(safari, "path"); err != nil {
			t.Fatal(err)
		}
		check(safari, "/Applications/Safari.app/", "com.apple.WebKit.Networking")
		if err := a.Add(safari, "name"); err != nil {
			t.Fatal(err)
		}
		check("Safari", "Safari Helper", "com.apple.WebKit.Networking")
	}
}

func TestPerAppRejectInvalid(t *testing.T) {
	dir := filepath.ToSlash(t.TempDir())
	root := filepath.VolumeName(dir) + "/"
	var a PerApp
	for _, bad := range []string{"", ".", "..", "relative/name", "*.exe", "regexp:.*", "test\x1b.exe", root, dir + "/../bad", dir + "//bad", "//server/share/app"} {
		if err := a.Add(bad, ""); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if a.Add("app", "path") == nil || a.Add(dir+"/", "name") == nil || a.Add("app", "unknown") == nil || len(a.Apps) > 0 {
		t.Fatal("accepted invalid mode")
	}
}

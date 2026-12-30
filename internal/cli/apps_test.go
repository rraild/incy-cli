package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"incy-cli/internal/bridge"
	"incy-cli/internal/prefs"
)

func TestAppsRunning(t *testing.T) {
	apps, err := runningApps()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	found := false
	for _, app := range apps {
		key := prefs.AppKey(app)
		if !filepath.IsAbs(app) || seen[key] {
			t.Fatal("expected unique absolute executable paths")
		}
		seen[key] = true
		// macOS can resolve /var to /private/var in proc_pidpath.
		if filepath.Base(app) == filepath.Base(exe) {
			found = true
		}
	}
	if !found {
		t.Fatal("running process list does not include the test executable")
	}
}

func TestAppsCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(`{"perAppProxyMode":"include","perAppProxyApps":["app.exe"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(want int, args ...string) prefs.PerApp {
		t.Helper()
		if code, err := language("ru").editApps(path, args, true); code != want || (err == nil) != (want == 0) {
			t.Fatalf("%v: code=%d err=%v", args, code, err)
		}
		got, err := prefs.LoadPerApp(path)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if a := run(1, "on"); a.Enabled || a.Mode != "include" {
		t.Fatal("replaced existing Desktop mode")
	}
	run(0, "bypass")
	exe := filepath.Join(t.TempDir(), "test app.exe")
	a := run(0, "add", "--path", exe)
	if !a.Enabled || a.Mode != "bypass" || a.Match[filepath.ToSlash(exe)] != "path" {
		t.Fatal(a)
	}
	if !run(2, "add", "sample.exe", "invalid/path").Equal(a) || !run(1, "remove", "app.exe", "missing").Equal(a) {
		t.Fatal("partial edit")
	}
	if a = run(0, "add", "--name", exe, "extra.exe"); len(a.Apps) != 3 || a.Match[filepath.ToSlash(exe)] != "name" {
		t.Fatal(a)
	}
	run(0, "list")
	run(0, "remove", exe, "extra.exe")
	if a = run(0, "off"); a.Enabled || len(a.Apps) != 1 || len(a.Match) != 0 {
		t.Fatal(a)
	}
	if a = run(0, "on"); !a.Enabled || a.Index("app.exe") != 0 {
		t.Fatal(a)
	}
}

func TestAppsPicker(t *testing.T) {
	m := testTUI()
	m.dirs.PrefsDir = t.TempDir()
	st := &bridge.Status{Mode: "tun", ServerID: m.servers[0].ID}
	m.connected, m.serviceReady = st, true
	if normalKey('a') != keyApps || normalKey('Ф') != keyApps {
		t.Fatal("missing application shortcut")
	}
	app := filepath.ToSlash(filepath.Join(t.TempDir(), "Браузер.exe"))
	p := &appPicker{running: []string{"other.exe", app, app}}
	p.rebuild("")
	m.apps = p
	typeText(m, "у/брау\r ь")
	if p.current() != app || len(p.view) != 1 || p.draft.Match[app] != "name" || !p.draft.Enabled {
		t.Fatal("search or selection failed")
	}
	typeText(m, "+Другой.exe\r")
	p.running = nil
	p.rebuild(p.current())
	typeText(m, "м")
	if !p.onlySelected || len(p.view) != 2 || p.current() != "Другой.exe" {
		t.Fatal("lost a selection on refresh")
	}
	if !strings.Contains(m.frame(25, 6), "Enter") || !strings.Contains(m.frame(100, 12), "Браузер.exe") {
		t.Fatal("missing list or controls")
	}
	if _, err := os.Stat(m.dirs.PrefsPath()); !os.IsNotExist(err) {
		t.Fatal("wrote before confirmation")
	}
	typeText(m, "\r")
	saved, err := prefs.LoadPerApp(m.dirs.PrefsPath())
	if err != nil || len(saved.Apps) != 2 || !saved.Enabled || m.apps != nil || !strings.Contains(m.msg, "service refresh") || m.connected != st {
		t.Fatal("save changed the connection or missed service refresh", err)
	}
	m.apps = &appPicker{original: saved, draft: saved.Clone()}
	m.apps.rebuild("")
	typeText(m, " v\x1b")
	if got, err := prefs.LoadPerApp(m.dirs.PrefsPath()); err != nil || !got.Equal(saved) || m.apps != nil {
		t.Fatal("cancel changed preferences")
	}
	if !m.handleKey(tuiEvent{key: keyText, r: 'q'}) || m.connected != st {
		t.Fatal("q disconnected VPN")
	}
}

func TestAppsComplete(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Пример.exe")
	if err := os.WriteFile(app, nil, 0600); err != nil {
		t.Fatal(err)
	}
	m := testTUI()
	m.apps = &appPicker{}
	typeText(m, "+"+filepath.Join(dir, "При")+"\t")
	if !strings.Contains(m.frame(33, 6), "Пример.exe▏") {
		t.Fatal("long path hides filename or cursor")
	}
	typeText(m, "\r")
	if m.apps.current() != filepath.ToSlash(app) || m.apps.tab == pathTab {
		t.Fatal("Tab did not complete an absolute path")
	}
}

func TestAppsTabs(t *testing.T) {
	m := testTUI()
	m.dirs.PrefsDir = t.TempDir()
	app := filepath.ToSlash(filepath.Join(t.TempDir(), "Editor.exe"))
	if err := os.WriteFile(app, nil, 0700); err != nil {
		t.Fatal(err)
	}
	p := &appPicker{installed: appCatalog{}, running: []string{"Browser.exe", "Media.exe"}}
	p.installed.add(app, "Редактор")
	p.installed.add(app, "Duplicate")
	p.installed.add(app+".missing", "Missing")
	p.rebuild("")
	m.apps = p
	typeText(m, "у/exe\r\x1b[B \x1b[C")
	if p.tab != installedTab || len(p.view) != 1 || !strings.Contains(m.frame(90, 10), "[Установленные приложения]") {
		t.Fatal("installed tab")
	}
	typeText(m, ".редак\r м")
	if p.current() != app || !p.onlySelected || p.draft.Index(app) < 0 {
		t.Fatal("installed selection")
	}
	typeText(m, "\x1bOCМой")
	if p.tab != pathTab || !strings.Contains(m.frame(25, 6), "Мой▏") {
		t.Fatal("manual tab")
	}
	typeText(m, "\x1b[C")
	if p.tab != processTab || p.current() != "Media.exe" || p.query != "exe" || p.onlySelected {
		t.Fatal("process view lost")
	}
	typeText(m, "\x1bOD\x1b[D")
	if p.tab != installedTab || p.query != "редак" || !p.onlySelected || p.current() != app {
		t.Fatal("installed view lost")
	}
	typeText(m, "\x1b[CФайл.exe\r")
	if p.tab != processTab || p.current() != "МойФайл.exe" || len(p.draft.Apps) != 3 {
		t.Fatal("draft lost")
	}
	typeText(m, "\r")
	got, err := prefs.LoadPerApp(m.dirs.PrefsPath())
	if err != nil || len(got.Apps) != 3 || got.Match[app] != "path" || got.Index("Media.exe") < 0 || got.Index("МойФайл.exe") < 0 {
		t.Fatal("shared draft did not persist", err)
	}
}

package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledDesktopEntries(t *testing.T) {
	dir := t.TempDir()
	user, system := filepath.Join(dir, "user"), filepath.Join(dir, "system")
	t.Setenv("XDG_DATA_HOME", user)
	t.Setenv("XDG_DATA_DIRS", system)
	t.Setenv("PATH", dir)
	write := func(path, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"test app", "hidden", "flatpak", "sh", "private"} {
		write(filepath.Join(dir, name), "dummy")
	}
	entry := func(root, id, fields string) {
		write(filepath.Join(root, "applications", id+".desktop"), "[Desktop Entry]\nType=Application\n"+fields+"\n[Desktop Action Other]\nExec=private\n")
	}
	entry(user, "editor", "Name=Editor\nName[ru]=Редактор\nExec=env APP=1 \"test app\" %U")
	entry(system, "hidden", "Exec=hidden")
	entry(user, "hidden", "Hidden=true")
	entry(system, "private", "NoDisplay=true\nExec=private")
	entry(system, "script", "Exec=sh -c cmd")
	entry(system, "bundle", "Exec=flatpak run other")
	app := filepath.Join(dir, "test app")
	for lang, want := range map[language]string{"ru": "Редактор", "en": "Editor"} {
		c := installedApps(lang)
		if len(c) != 1 || c[app].name != want {
			t.Fatalf("%s: %v", lang, c)
		}
	}
	if desktopExecutable(`"test app`) != "" || desktopExecutable("$HOME/editor") != "" {
		t.Fatal("invalid executable")
	}
}

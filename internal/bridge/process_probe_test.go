package bridge

import (
	"os"
	"path/filepath"
	"testing"

	"incy-cli/internal/paths"
	"incy-cli/internal/prefs"
)

func TestLocalProcessProbe(t *testing.T) {
	mode := os.Getenv("INCY_TEST_PROCESS")
	if mode == "" {
		t.Skip("requires INCY Desktop")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	app := exe
	match := "path"
	want := "direct"
	switch mode {
	case "path":
	case "name":
		match = "name"
	case "folder":
		app = filepath.Dir(exe) + "/"
	case "other-path":
		app = filepath.Join(filepath.Dir(exe), "other", filepath.Base(exe))
		want = "proxy"
	case "negative":
		app = "not-the-probe.exe"
		match = "name"
		want = "proxy"
	default:
		t.Fatal("expected path, name, folder, other-path or negative")
	}
	a := prefs.PerApp{Enabled: true, Mode: "bypass"}
	if err := a.Add(app, match); err != nil {
		t.Fatal(err)
	}
	processes, err := a.Processes()
	if err != nil {
		t.Fatal(err)
	}
	global := true
	rp := &RoutingProfile{GlobalProxy: &global, DomainStrategy: "AsIs", RouteOrder: "block-proxy-direct", processes: processes}
	got, err := rp.probe(paths.Detect().GeoDir(), "example.test")
	if err != nil || got != want {
		t.Fatalf("got %q want %q: %v", got, want, err)
	}
}

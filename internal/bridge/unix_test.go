//go:build linux || darwin

package bridge

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUnixCore(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("native ABI test requires cc")
	}
	flag := "-shared"
	if runtime.GOOS == "darwin" {
		flag = "-dynamiclib"
	}
	lib := filepath.Join(t.TempDir(), "fixture.so")
	if out, err := exec.Command(cc, flag, "-fPIC", "-o", lib, "testdata/core.c").CombinedOutput(); err != nil {
		t.Fatalf("compile fixture: %v: %s", err, out)
	}
	c, err := Open(lib)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start("bad"); err == nil || !strings.Contains(err.Error(), "bad config") {
		t.Fatalf("start: %v", err)
	}
	if err := c.SetAssetsPath("geo files"); err != nil {
		t.Fatal(err)
	}
	if err := c.Start("{}"); err != nil || !c.IsRunning() {
		t.Fatalf("start: %v", err)
	}
	if ms, err := c.Ping("localhost", "test", 3); err != nil || ms != 21 {
		t.Fatalf("ping: %d, %v", ms, err)
	}
	if err := c.Stop(); err != nil || c.IsRunning() {
		t.Fatalf("stop: %v", err)
	}
	if ms, err := c.PingConfig("{}", 5, "test"); err != nil || ms != 42 {
		t.Fatalf("config: %d, %v", ms, err)
	}
	c.Close()
	c, err = Open(lib)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for range 2 {
		if v, err := c.Version(); err != nil || v != "fixture" {
			t.Fatalf("version: %s, %v", v, err)
		}
	}
	var ms int64
	r, err := RawCall(lib, "IncycorePingConfig", "bad", 5, "test", "", &ms)
	if err != nil || RawString(r) != "bad ping" {
		t.Fatalf("raw call: %v", err)
	}
}

func TestDaemonLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	release, err := lockDaemon()
	if err != nil {
		t.Fatal(err)
	}
	if unlock, err := lockDaemon(); err == nil {
		unlock()
		release()
		t.Fatal("second daemon acquired the lock")
	}
	release()
	unlock, err := lockDaemon()
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

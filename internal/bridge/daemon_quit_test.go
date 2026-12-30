package bridge

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestQuitDaemon(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"LOCALAPPDATA", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(name, dir)
	}
	if rel, err := filepath.Rel(dir, statusFilePath()); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("test cache not isolated")
	}
	if _, err := StateDir(); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ln.SetDeadline(time.Now().Add(5 * time.Second))
	st := Status{Addr: ln.Addr().String(), Token: "test-only"}
	if err := writeStatus(st); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		// The first connection checks liveness, the second sends stop.
		probe, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		probe.Close()
		c, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		var req struct{ Cmd, Token string }
		if err := json.NewDecoder(c).Decode(&req); err != nil {
			done <- err
			return
		}
		ok := req.Cmd == "stop" && req.Token == st.Token
		if err := json.NewEncoder(c).Encode(map[string]bool{"ok": ok}); err != nil {
			done <- err
			return
		}
		done <- os.Remove(statusFilePath())
	}()
	stopErr := stopDaemon()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if stopErr != nil {
		t.Fatal(stopErr)
	}
	if err := stopDaemon(); err != nil {
		t.Fatal("repeated quit", err)
	}
	if err := os.WriteFile(statusFilePath(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := stopDaemon(); err == nil {
		t.Fatal("ignored unreadable status")
	}
}

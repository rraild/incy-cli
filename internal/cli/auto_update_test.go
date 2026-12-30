package cli

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAutoUpdate(t *testing.T) {
	srv := releaseServer(t, []byte("new"), "", true)
	dir := t.TempDir()
	exe := filepath.Join(dir, "test.exe")
	stamp := filepath.Join(dir, "cache", "update-check")
	if err := os.WriteFile(exe, []byte("local"), 0o755); err != nil {
		t.Fatal(err)
	}
	check := func(version, api, want string) {
		t.Helper()
		if got, err := autoUpdate(t.Context(), version, exe, stamp, api, srv.Client()); err != nil || got != want {
			t.Fatalf("%s: tag %q, err %v", version, got, err)
		}
	}
	check("v0.2.0+local", srv.URL, "")
	check("v0.1.0+local", "invalid URL", "") // recent check skips HTTP
	yesterday := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(stamp, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}
	check("v0.1.0+local", srv.URL, "v0.2.0")
	for file, want := range map[string]string{exe: "new", backupPath(exe): "local"} {
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", filepath.Base(file), data, err)
		}
	}
}

func TestAutoUpdateRetry(t *testing.T) {
	dir := t.TempDir()
	exe, stamp := filepath.Join(dir, "test.exe"), filepath.Join(dir, "stamp")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer slow.Close()
	done := make(chan error, 1)
	go func() {
		_, err := autoUpdate(ctx, "v0.1.0", exe, stamp, slow.URL, slow.Client())
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("unexpected early exit: %v", err)
	}
	if _, err := autoUpdate(t.Context(), "v0.1.0", exe, stamp, "", nil); err == nil || !strings.Contains(err.Error(), "уже выполняется") {
		t.Errorf("parallel update: %v", err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	bad := releaseServer(t, []byte("new"), strings.Repeat("0", 64)+"  "+releaseExeAsset, true)
	if _, err := autoUpdate(t.Context(), "v0.1.0", exe, stamp, bad.URL, bad.Client()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("checksum check: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != "test.exe" {
		t.Fatalf("failed check left files: %v %v", files, err)
	}
	good := releaseServer(t, []byte("new"), "", true)
	if tag, err := autoUpdate(t.Context(), "v0.1.0", exe, stamp, good.URL, good.Client()); err != nil || tag != "v0.2.0" {
		t.Fatalf("retry: %s %v", tag, err)
	}
}

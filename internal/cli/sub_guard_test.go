package cli

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"incy-cli/internal/incydb"
	"incy-cli/internal/subs"
	_ "modernc.org/sqlite"
)

func TestRunSubRefreshAbortsOnFailureAndPreconditions(t *testing.T) {
	dbPath := newRefreshTestDB(t)
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "provider down", http.StatusBadGateway)
	}))
	defer failSrv.Close()
	raw, _ := sql.Open("sqlite", dbPath)
	if _, err := raw.Exec(`UPDATE subscriptions SET url = ? WHERE id='sub-a'`, failSrv.URL+"/private?token=topsecret"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	backupDir := filepath.Join(t.TempDir(), "backups")
	var out bytes.Buffer
	fetches := 0
	env := subRefreshEnv{
		dbPath:           dbPath,
		backupDir:        backupDir,
		guiRunning:       func() bool { return false },
		cliConnected:     func() bool { return false },
		serviceInstalled: func() bool { return false },
		now:              func() time.Time { return time.UnixMilli(1_800_000_000_000) },
		timeout:          5 * time.Second,
		out:              &out,
	}
	err := runSubRefresh(env, "1")
	if err == nil || !strings.Contains(err.Error(), "база не изменена") {
		t.Fatalf("error: %v", err)
	}
	if strings.Contains(err.Error(), "topsecret") || strings.Contains(err.Error(), "private") {
		t.Fatalf("error leaks URL: %v", err)
	}
	if entries, _ := os.ReadDir(backupDir); len(entries) != 0 {
		t.Fatalf("backup created on failed refresh: %v", entries)
	}
	db, err := incydb.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	servers, _ := db.Servers()
	db.Close()
	if len(servers) != 2 || servers[0].Name != "Alpha" {
		t.Fatalf("database changed on failed refresh: %+v", servers)
	}

	// Desktop open: refuse before fetching.
	env.fetch = func(ctx context.Context, rawURL string, fallbackHosts []string) (*subs.FetchResult, error) {
		fetches++
		return nil, fmt.Errorf("must not be called")
	}
	env.guiRunning = func() bool { return true }
	if err := runSubRefresh(env, "1"); err == nil || !strings.Contains(err.Error(), "INCY Desktop") {
		t.Fatalf("gui precondition: %v", err)
	}
	// CLI connected: refuse before fetching.
	env.guiRunning = func() bool { return false }
	env.cliConnected = func() bool { return true }
	if err := runSubRefresh(env, "1"); err == nil || !strings.Contains(err.Error(), "incy-cli off") {
		t.Fatalf("cli precondition: %v", err)
	}
	if fetches != 0 {
		t.Fatalf("fetch called despite precondition: %d", fetches)
	}
}

func TestRunSubRefreshRejectsUnsupportedJSON(t *testing.T) {
	dbPath := newRefreshTestDB(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"outbounds":[{"protocol":"vless"}]}`)
	}))
	defer srv.Close()
	raw, _ := sql.Open("sqlite", dbPath)
	raw.Exec(`UPDATE subscriptions SET url = ? WHERE id='sub-a'`, srv.URL+"/sub")
	raw.Close()
	env := subRefreshEnv{
		dbPath:           dbPath,
		backupDir:        filepath.Join(t.TempDir(), "backups"),
		guiRunning:       func() bool { return false },
		cliConnected:     func() bool { return false },
		serviceInstalled: func() bool { return false },
		timeout:          5 * time.Second,
		out:              &bytes.Buffer{},
	}
	if err := runSubRefresh(env, "1"); err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("error: %v", err)
	}
	db, err := incydb.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	list, _ := db.Subscriptions()
	if list[0].ServersCount != 2 {
		t.Fatalf("subscription changed: %+v", list[0])
	}
}

func TestRefreshPreviewAndGuards(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
		ok   bool
	}{
		{[]string{"--dry-run", "1"}, "--replace-groups --allow-partial", true},
		{[]string{"1", "--dry-run", "--replace-groups", "--allow-partial"}, "удалить 1", true},
		{nil, "--replace-groups --allow-partial", false},
		{[]string{"1", "--allow-partial"}, "--replace-groups", false},
		{[]string{"--replace-groups", "1"}, "--allow-partial", false},
	} {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			selector, opts, err := parseRefreshArgs(tc.args)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			env := subRefreshEnv{
				refreshOptions: opts, dbPath: newRefreshTestDB(t), out: &out,
				backupDir:  filepath.Join(t.TempDir(), "backups"),
				guiRunning: func() bool { return false }, cliConnected: func() bool { return false },
				serviceInstalled: func() bool { t.Fatal("preview reached service"); return false },
				fetch: func(context.Context, string, []string) (*subs.FetchResult, error) {
					return &subs.FetchResult{Body: []byte("vless://u@alpha.example.test:443#Alpha\ntopsecret://key@other.example.test")}, nil
				},
			}
			before, err := os.ReadFile(env.dbPath)
			if err != nil {
				t.Fatal(err)
			}
			err = runSubRefresh(env, selector)
			if (err == nil) != tc.ok || !strings.Contains(out.String(), tc.want) || !strings.Contains(out.String(), "групп Desktop: 1") || strings.Contains(out.String(), "topsecret") {
				t.Fatalf("preview %q: %v", out.String(), err)
			}
			after, err := os.ReadFile(env.dbPath)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("database changed")
			}
			if _, err := os.Stat(env.backupDir); !os.IsNotExist(err) {
				t.Fatal("unexpected backup")
			}
		})
	}
}

func TestRefreshRechecksBeforeWrite(t *testing.T) {
	for _, mode := range []string{"changed-url", "desktop-started", "backup-failed", "success"} {
		t.Run(mode, func(t *testing.T) {
			path := newRefreshTestDB(t)
			raw, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if _, err := raw.Exec(`UPDATE servers SET fullConfigJson='{"routing":{"balancers":[]}}' WHERE id='grp-1'`); err != nil {
				t.Fatal(err)
			}
			started := false
			env := subRefreshEnv{
				dbPath: path, backupDir: filepath.Join(t.TempDir(), "backups"),
				guiRunning: func() bool { return started }, cliConnected: func() bool { return false },
				serviceInstalled: func() bool { return false },
				now:              func() time.Time { return time.Unix(1, 0) },
				fetch: func(context.Context, string, []string) (*subs.FetchResult, error) {
					if mode == "changed-url" {
						if _, err := raw.Exec(`UPDATE subscriptions SET url='https://example.test/new' WHERE id='sub-a'`); err != nil {
							t.Fatal(err)
						}
					}
					started = mode == "desktop-started"
					return &subs.FetchResult{Body: []byte("trojan://test@new.example.test:443#New")}, nil
				},
			}
			if mode == "backup-failed" {
				env.backupDir = path
			}
			err = runSubRefresh(env, "1")
			if (err == nil) != (mode == "success") {
				t.Fatalf("refresh: %v", err)
			}
			var count int
			if err := raw.QueryRow(`SELECT COUNT(*) FROM servers WHERE name='New'`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if (count == 1) != (mode == "success") {
				t.Fatalf("new rows: %d", count)
			}
			if mode == "success" {
				if err := runSubRefresh(env, "1"); err != nil {
					t.Fatal(err)
				}
				files, err := os.ReadDir(env.backupDir)
				if err != nil || len(files) != 2 {
					t.Fatalf("backup collision: %d %v", len(files), err)
				}
			}
		})
	}
}

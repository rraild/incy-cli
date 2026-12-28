package cli

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"incy-cli/internal/incydb"
	"incy-cli/internal/subs"
)

func newRefreshTestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "incy.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	_, err = raw.Exec(`
		CREATE TABLE servers (
			id TEXT PRIMARY KEY NOT NULL,
			name TEXT NOT NULL,
			address TEXT NOT NULL,
			port INTEGER NOT NULL,
			proxyProtocol TEXT NOT NULL,
			uuid TEXT NOT NULL DEFAULT '',
			password TEXT,
			method TEXT,
			flow TEXT,
			encryption TEXT NOT NULL DEFAULT 'none',
			alterId INTEGER,
			network TEXT NOT NULL DEFAULT 'tcp',
			security TEXT NOT NULL DEFAULT 'none',
			sni TEXT,
			fingerprint TEXT,
			publicKey TEXT,
			shortId TEXT,
			spiderX TEXT,
			path TEXT,
			host TEXT,
			serviceName TEXT,
			authority TEXT,
			alpn TEXT,
			headerType TEXT,
			xhttpMode TEXT,
			xhttpExtra TEXT,
			finalmask TEXT,
			hy2Obfs TEXT,
			hy2ObfsPassword TEXT,
			hy2UpMbps INTEGER,
			hy2DownMbps INTEGER,
			isActive INTEGER NOT NULL DEFAULT 0,
			fullConfigJson TEXT,
			subscriptionId TEXT,
			latency INTEGER,
			createdAt INTEGER NOT NULL,
			orderIndex INTEGER NOT NULL DEFAULT 0
		);
		CREATE TABLE subscriptions (
			id TEXT PRIMARY KEY NOT NULL,
			name TEXT NOT NULL,
			customName TEXT,
			url TEXT NOT NULL,
			isEnabled INTEGER NOT NULL DEFAULT 1,
			serversCount INTEGER NOT NULL DEFAULT 0,
			lastUpdated INTEGER,
			userInfoUpload INTEGER,
			userInfoDownload INTEGER,
			userInfoTotal INTEGER,
			userInfoExpire INTEGER,
			supportURL TEXT,
			webPageURL TEXT,
			announceURL TEXT,
			announce TEXT,
			fallbackHostsCsv TEXT NOT NULL DEFAULT '',
			orderIndex INTEGER NOT NULL DEFAULT 0
		);
		INSERT INTO subscriptions (id, name, url, serversCount, isEnabled, lastUpdated, orderIndex) VALUES
			('sub-a', 'Provider A', 'https://example.test/old?token=oldsecret', 2, 1, 1000, 0),
			('sub-b', 'Provider B', 'https://example.test/b', 0, 0, 1000, 1);
		INSERT INTO servers (id, name, address, port, proxyProtocol, uuid, password, encryption, network, security, fullConfigJson, subscriptionId, createdAt, orderIndex) VALUES
			('keep-trojan', 'Alpha', 'alpha.example.test', 443, 'VLESS', '11111111-1111-4111-8111-111111111111', NULL, 'none', 'tcp', 'tls', '{"outbounds":[]}', 'sub-a', 111, 0),
			('grp-1', 'Group', 'example.test', 1, 'VLESS', '', NULL, 'none', 'tcp', 'none', '{"routing":{"balancers":[{"tag":"b"}]}}', 'sub-a', 222, 1);
	`)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSelectSubscriptions(t *testing.T) {
	list := []incydb.Subscription{
		{ID: "aaaaaaaa-1111", Name: "Provider One", IsEnabled: true},
		{ID: "aaaaaaaa-2222", Name: "Provider Two", IsEnabled: false},
		{ID: "bbbbbbbb-3333", Name: "Другая", IsEnabled: true},
	}
	cases := []struct {
		sel   string
		want  []string
		bad   bool
		words string
	}{
		{"all", []string{"Provider One", "Другая"}, false, ""},
		{"", []string{"Provider One", "Другая"}, false, ""},
		{"2", []string{"Provider Two"}, false, ""},
		{"#3", []string{"Другая"}, false, ""},
		{"1", []string{"Provider One"}, false, ""},
		{"provider two", []string{"Provider Two"}, false, ""},
		{"provider", nil, true, "несколько"},
		{"друг", []string{"Другая"}, false, ""},
		{"bbbbbbbb", []string{"Другая"}, false, ""},
		{"aaaaaaaa-1111", []string{"Provider One"}, false, ""},
		{"4", nil, true, "нет подписки"},
		{"missing", nil, true, "не найдена"},
	}
	for _, tc := range cases {
		got, err := selectSubscriptions(list, tc.sel)
		if tc.bad {
			if err == nil || !strings.Contains(err.Error(), tc.words) {
				t.Fatalf("selector %q: err=%v, want %q", tc.sel, err, tc.words)
			}
			continue
		}
		if err != nil {
			t.Fatalf("selector %q: %v", tc.sel, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("selector %q: got %d", tc.sel, len(got))
		}
		for i := range got {
			if got[i].Name != tc.want[i] {
				t.Fatalf("selector %q: got %q want %q", tc.sel, got[i].Name, tc.want[i])
			}
		}
	}
}

func TestRunSubRefreshEndToEnd(t *testing.T) {
	dbPath := newRefreshTestDB(t)
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		if r.URL.Query().Get("token") != "topsecret" {
			http.Error(w, "bad token", http.StatusForbidden)
			return
		}
		w.Header().Set("Subscription-Userinfo", "upload=11; download=22; total=33; expire=1800000000")
		links := "vless://11111111-1111-4111-8111-111111111111@alpha.example.test:443?security=tls&sni=alpha.example.test#Alpha\n" +
			"trojan://trpass@beta.example.test:8443?security=tls&sni=beta.example.test#Beta\n" +
			"wireguard://wk@example.test:51820#WG\n"
		fmt.Fprint(w, base64.StdEncoding.EncodeToString([]byte(links)))
	}))
	defer srv.Close()

	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE subscriptions SET url = ? WHERE id='sub-a'`, srv.URL+"/sub?token=topsecret"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	var out bytes.Buffer
	backupDir := filepath.Join(t.TempDir(), "backups")
	env := subRefreshEnv{
		dbPath:           dbPath,
		backupDir:        backupDir,
		guiRunning:       func() bool { return false },
		cliConnected:     func() bool { return false },
		serviceInstalled: func() bool { return true },
		now:              func() time.Time { return time.UnixMilli(1_800_000_000_000) },
		timeout:          5 * time.Second,
		out:              &out,
	}
	if err := runSubRefresh(env, "all"); err != nil {
		t.Fatal(err)
	}
	if gotUA != subs.DefaultUserAgent {
		t.Fatalf("user agent: %q", gotUA)
	}
	text := out.String()
	for _, want := range []string{
		"Обновляю «Provider A»", "новых 1, обновлено 1, удалено 1",
		"пропущено неподдерживаемых ссылок: 1 (wireguard: 1)",
		"строки-группы/балансировщики (1)", "service refresh",
		"Резервная копия базы: ",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
	for _, secret := range []string{"topsecret", "oldsecret", "trpass", "trojan://", "wireguard://"} {
		if strings.Contains(text, secret) {
			t.Fatalf("output leaks %q:\n%s", secret, text)
		}
	}

	db, err := incydb.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	list, err := db.Subscriptions()
	if err != nil {
		t.Fatal(err)
	}
	a := list[0]
	if a.ServersCount != 2 || a.Upload != 11 || a.Download != 22 || a.Total != 33 || a.Expire != 1800000000 {
		t.Fatalf("sub-a: %+v", a)
	}
	if list[1].ServersCount != 0 || list[1].Name != "Provider B" {
		t.Fatalf("sub-b changed: %+v", list[1])
	}
	servers, err := db.Servers()
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 {
		t.Fatalf("servers: %+v", servers)
	}
	byName := map[string]incydb.Server{}
	for _, s := range servers {
		byName[s.Name] = s
	}
	alpha := byName["Alpha"]
	if alpha.ID != "keep-trojan" || alpha.Address != "alpha.example.test" || alpha.Protocol != "VLESS" {
		t.Fatalf("alpha: %+v", alpha)
	}
	beta := byName["Beta"]
	if beta.ID == "" || beta.ID == "keep-trojan" || beta.Protocol != "TROJAN" || beta.Port != 8443 {
		t.Fatalf("beta: %+v", beta)
	}
	if !strings.Contains(alpha.FullConfig, `"dns_out"`) || !strings.Contains(beta.FullConfig, `"remarks":"Beta"`) {
		t.Fatalf("configs not synthesised")
	}

	matches, _ := filepath.Glob(filepath.Join(backupDir, "incy-*.db"))
	if len(matches) != 1 {
		t.Fatalf("backups: %v", matches)
	}
	backupDB, err := incydb.Open(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backupDB.Close()
	oldServers, err := backupDB.Servers()
	if err != nil || len(oldServers) != 2 {
		t.Fatalf("backup servers: %v %v", len(oldServers), err)
	}
}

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

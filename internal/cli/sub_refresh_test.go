package cli

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"incy-cli/internal/incydb"
	"incy-cli/internal/subs"
	_ "modernc.org/sqlite"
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
		refreshOptions:   refreshOptions{replaceGroups: true, allowPartial: true},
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
		"Загружаю «Provider A»", "новых 1, обновлено 1, удалено 1",
		"пропущено ссылок: 1 (wireguard: 1)",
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

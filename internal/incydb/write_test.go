package incydb

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newWriteTestDB(t *testing.T) string {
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
		INSERT INTO subscriptions (id, name, url, serversCount, isEnabled, lastUpdated, userInfoUpload, userInfoDownload, userInfoTotal, userInfoExpire, supportURL, orderIndex) VALUES
			('sub-a', 'Provider A', 'https://example.test/sub-a?token=old', 3, 1, 1000, 10, 20, 100, 5000, 'https://old-support.example.test', 0),
			('sub-b', 'Provider B', 'https://example.test/sub-b', 1, 1, 1000, 1, 2, 3, 4, NULL, 1);
		INSERT INTO servers (id, name, address, port, proxyProtocol, uuid, password, encryption, network, security, isActive, fullConfigJson, subscriptionId, latency, createdAt, orderIndex) VALUES
			('keep-1', 'Alpha', 'old.example.test', 443, 'VLESS', 'u1', NULL, 'none', 'tcp', 'tls', 1, '{"outbounds":[]}', 'sub-a', 50, 111, 0),
			('grp-1', 'Group', 'example.test', 1, 'VLESS', '', NULL, 'none', 'tcp', 'none', 0, '{"routing":{"balancers":[{"tag":"b"}]}}', 'sub-a', -1, 222, 1),
			('drop-1', 'Old', 'old.example.test', 443, 'VLESS', 'u2', NULL, 'none', 'tcp', 'tls', 0, '{"outbounds":[]}', 'sub-a', -1, 333, 2),
			('other-1', 'Other', 'other.example.test', 443, 'TROJAN', 'u3', 'pw', 'none', 'tcp', 'tls', 0, '{"outbounds":[]}', 'sub-b', -1, 444, 3);
	`)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRefreshSubscriptionsPreservesIDsAndOtherRows(t *testing.T) {
	path := newWriteTestDB(t)
	wdb, err := OpenForWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.UnixMilli(1_800_000_000_000)
	updates := []SubscriptionUpdate{{
		SubscriptionID: "sub-a",
		ReplaceGroups:  true,
		Servers: []ServerInput{
			{Name: "Alpha", Address: "new.example.test", Port: 443, Protocol: "VLESS", UUID: "u1", Encryption: "none", Network: "tcp", Security: "tls", FullConfig: `{"outbounds":[{"tag":"proxy"}]}`},
			{Name: "Beta", Address: "beta.example.test", Port: 8443, Protocol: "SHADOWSOCKS", Password: "pw", Method: "aes-256-gcm", Encryption: "none", Network: "tcp", Security: "none", FullConfig: `{"outbounds":[{"tag":"proxy"}]}`},
		},
		UserInfo:   &UserInfoUpdate{Upload: 100, Download: 200, Total: 1000, Expire: 1800000000},
		SupportURL: "https://support.example.test",
	}}
	res, err := wdb.RefreshSubscriptions(updates, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 {
		t.Fatalf("results: %+v", res)
	}
	r := res[0]
	if r.ServersCount != 2 || r.Added != 1 || r.Updated != 1 || r.Removed != 2 || r.GroupsRemoved != 1 {
		t.Fatalf("result: %+v", r)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	servers, err := db.Servers()
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 3 {
		t.Fatalf("servers: %+v", servers)
	}
	byName := map[string]Server{}
	for _, s := range servers {
		byName[s.Name] = s
	}
	alpha, ok := byName["Alpha"]
	if !ok || alpha.ID != "keep-1" || alpha.Address != "new.example.test" || alpha.OrderIndex != 0 || alpha.IsActive {
		t.Fatalf("alpha: %+v", alpha)
	}
	beta, ok := byName["Beta"]
	if !ok || beta.ID == "" || beta.ID == "keep-1" || beta.OrderIndex != 1 || beta.IsActive {
		t.Fatalf("beta: %+v", beta)
	}
	other, ok := byName["Other"]
	if !ok || other.ID != "other-1" || other.OrderIndex != 3 {
		t.Fatalf("other: %+v", other)
	}
	if _, ok := byName["Group"]; ok {
		t.Fatal("group row survived")
	}
	if _, ok := byName["Old"]; ok {
		t.Fatal("removed row survived")
	}

	subs, err := db.Subscriptions()
	if err != nil {
		t.Fatal(err)
	}
	a, b := subs[0], subs[1]
	if a.ServersCount != 2 || a.Upload != 100 || a.Download != 200 || a.Total != 1000 || a.Expire != 1800000000 {
		t.Fatalf("sub-a: %+v", a)
	}
	if b.ServersCount != 1 || b.Upload != 1 || b.Total != 3 || b.FallbackHosts != "" {
		t.Fatalf("sub-b changed: %+v", b)
	}
	if b.Name != "Provider B" || !b.IsEnabled {
		t.Fatalf("sub-b: %+v", b)
	}

	// second update without provider quota keeps the stored quota
	res2, err := wdb.RefreshSubscriptions([]SubscriptionUpdate{{
		SubscriptionID: "sub-a",
		Servers:        updates[0].Servers,
	}}, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if res2[0].Added != 0 || res2[0].Updated != 2 || res2[0].GroupsRemoved != 0 {
		t.Fatalf("second result: %+v", res2)
	}
	wdb.Close()

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var lastUpdated int64
	var upd, total, support string
	if err := raw.QueryRow(`SELECT lastUpdated, userInfoUpload, userInfoTotal, supportURL FROM subscriptions WHERE id='sub-a'`).
		Scan(&lastUpdated, &upd, &total, &support); err != nil {
		t.Fatal(err)
	}
	if lastUpdated != now.Add(time.Hour).UnixMilli() || upd != "100" || total != "1000" || support != "https://support.example.test" {
		t.Fatalf("meta after second update: %d %s %s %s", lastUpdated, upd, total, support)
	}
	var createdAt, orderIndex, active int64
	if err := raw.QueryRow(`SELECT createdAt, orderIndex, isActive FROM servers WHERE id='keep-1'`).
		Scan(&createdAt, &orderIndex, &active); err != nil {
		t.Fatal(err)
	}
	if createdAt != 111 || orderIndex != 0 || active != 0 {
		t.Fatalf("keep-1 row: created=%d order=%d active=%d", createdAt, orderIndex, active)
	}
}

func TestRefreshSubscriptionsOrderCollisionAndRollback(t *testing.T) {
	path := newWriteTestDB(t)
	wdb, err := OpenForWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer wdb.Close()

	// Put another subscription's row at order 1, the slot sub-a would need
	// for its second refreshed server.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE servers SET orderIndex = 0 WHERE id = 'drop-1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE servers SET orderIndex = 1 WHERE id = 'other-1'`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	servers := []ServerInput{
		{Name: "Alpha", Address: "a.example.test", Port: 443, Protocol: "VLESS", UUID: "u1", Encryption: "none", Network: "tcp", Security: "tls", FullConfig: `{}`},
		{Name: "Beta", Address: "b.example.test", Port: 443, Protocol: "VLESS", UUID: "u2", Encryption: "none", Network: "tcp", Security: "tls", FullConfig: `{}`},
	}
	res, err := wdb.RefreshSubscriptions([]SubscriptionUpdate{{SubscriptionID: "sub-a", Servers: servers, ReplaceGroups: true}}, time.UnixMilli(5))
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Updated != 1 || res[0].Added != 1 || res[0].Removed != 2 || res[0].GroupsRemoved != 1 {
		t.Fatalf("result: %+v", res[0])
	}
	var dup int
	raw, _ = sql.Open("sqlite", path)
	if err := raw.QueryRow(`SELECT COUNT(*) FROM (SELECT orderIndex FROM servers GROUP BY orderIndex HAVING COUNT(*) > 1)`).Scan(&dup); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if dup != 0 {
		t.Fatalf("duplicate orderIndex groups: %d", dup)
	}

	// A failing update rolls the whole transaction back.
	_, err = wdb.RefreshSubscriptions([]SubscriptionUpdate{
		{SubscriptionID: "sub-a", Servers: []ServerInput{{Name: "Gamma", Address: "g.example.test", Port: 1, Protocol: "VLESS", UUID: "g", Encryption: "none", Network: "tcp", Security: "none", FullConfig: `{}`}}},
		{SubscriptionID: "missing-sub", Servers: []ServerInput{{Name: "X", Address: "x.example.test", Port: 1, Protocol: "VLESS", UUID: "x", Encryption: "none", Network: "tcp", Security: "none", FullConfig: `{}`}}},
	}, time.UnixMilli(6))
	if err == nil {
		t.Fatal("missing subscription accepted")
	}
	raw, _ = sql.Open("sqlite", path)
	defer raw.Close()
	var count int
	var name string
	if err := raw.QueryRow(`SELECT COUNT(*) FROM servers WHERE subscriptionId='sub-a'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("rolled back row count: %d", count)
	}
	if err := raw.QueryRow(`SELECT name FROM servers WHERE id='keep-1'`).Scan(&name); err != nil || name != "Alpha" {
		t.Fatalf("old keep-1 row lost after rollback: %q %v", name, err)
	}
	var gamma int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM servers WHERE name='Gamma'`).Scan(&gamma); err != nil {
		t.Fatal(err)
	}
	if gamma != 0 {
		t.Fatalf("rolled back Gamma rows: %d", gamma)
	}
	var missing int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM servers WHERE subscriptionId='missing-sub'`).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if missing != 0 {
		t.Fatalf("rolled back missing-sub rows: %d", missing)
	}
}

func TestBackupSnapshotIsConsistent(t *testing.T) {
	path := newWriteTestDB(t)
	wdb, err := OpenForWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer wdb.Close()
	dst := filepath.Join(t.TempDir(), "backups", "incy-test.db")
	if err := wdb.Backup(dst); err != nil {
		t.Fatal(err)
	}
	if err := wdb.Backup(dst); err == nil {
		t.Fatal("existing backup overwritten")
	}
	b, err := sql.Open("sqlite", dst)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var n int
	if err := b.QueryRow(`SELECT COUNT(*) FROM servers`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("backup rows: %d", n)
	}
	var dropped string
	if err := b.QueryRow(`SELECT id FROM servers WHERE id='drop-1'`).Scan(&dropped); err != nil || !strings.Contains(dropped, "drop") {
		t.Fatalf("backup content: %q %v", dropped, err)
	}
}

func TestRefreshRejectsGroupsInLiveTransaction(t *testing.T) {
	path := newWriteTestDB(t)
	writer, err := OpenForWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	updates := []SubscriptionUpdate{{SubscriptionID: "sub-a", Servers: []ServerInput{{Name: "New", Address: "new.example.test", Port: 443, Protocol: "VLESS", UUID: "test", FullConfig: `{}`}}}}
	if _, err := writer.RefreshSubscriptions(updates, time.Now()); err == nil || !strings.Contains(err.Error(), "--replace-groups") {
		t.Fatalf("missing guard: %v", err)
	}
	var count int
	if err := writer.db.QueryRow(`SELECT COUNT(*) FROM servers WHERE id='grp-1'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("group missing: %v", err)
	}
}

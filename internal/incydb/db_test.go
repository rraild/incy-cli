package incydb

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSubscriptionsReadQuota(t *testing.T) {
	path := filepath.Join(t.TempDir(), "incy.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`
		CREATE TABLE subscriptions (
			id TEXT, name TEXT, customName TEXT, url TEXT,
			serversCount INTEGER, isEnabled INTEGER, orderIndex INTEGER,
			userInfoUpload INTEGER, userInfoDownload INTEGER,
			userInfoTotal INTEGER, userInfoExpire INTEGER,
			fallbackHostsCsv TEXT NOT NULL DEFAULT ''
		);
		INSERT INTO subscriptions VALUES
			('sub-a', 'Provider A', 'My A', 'https://example.test/sub-a', 3, 1, 0, 1000, 2000, 50000, 1798761600, 'b.example.test,c.example.test'),
			('sub-b', 'Provider B', NULL, 'https://example.test/sub-b', 1, 0, 1, NULL, NULL, NULL, NULL, '');
	`)
	if err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	subs, err := db.Subscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 2 {
		t.Fatalf("subscriptions: %#v", subs)
	}
	a := subs[0]
	if a.ID != "sub-a" || a.Name != "My A" || !a.IsEnabled || a.ServersCount != 3 ||
		a.Upload != 1000 || a.Download != 2000 || a.Total != 50000 || a.Expire != 1798761600 ||
		a.FallbackHosts != "b.example.test,c.example.test" {
		t.Fatalf("sub-a: %#v", a)
	}
	b := subs[1]
	if b.ID != "sub-b" || b.Name != "Provider B" || b.IsEnabled ||
		b.Upload != 0 || b.Download != 0 || b.Total != 0 || b.Expire != 0 {
		t.Fatalf("sub-b: %#v", b)
	}
}

func TestSubscriptionsOnOldSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "incy.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`
		CREATE TABLE subscriptions (
			id TEXT, name TEXT, url TEXT,
			serversCount INTEGER, isEnabled INTEGER, orderIndex INTEGER
		);
		INSERT INTO subscriptions VALUES
			('sub-old', 'Old Provider', 'https://example.test/old', 2, 1, 0);
	`)
	if err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	subs, err := db.Subscriptions()
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 1 {
		t.Fatalf("subscriptions: %#v", subs)
	}
	s := subs[0]
	if s.ID != "sub-old" || s.Name != "Old Provider" || !s.IsEnabled ||
		s.Upload != 0 || s.Total != 0 || s.Expire != 0 || s.FallbackHosts != "" {
		t.Fatalf("old subscription: %#v", s)
	}
}

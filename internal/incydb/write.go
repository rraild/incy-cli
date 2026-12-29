package incydb

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
)

// ServerInput is one server row produced by a subscription refresh.
type ServerInput struct {
	Name     string
	Address  string
	Port     int
	Protocol string

	UUID       string
	Password   string
	Method     string
	Flow       string
	Encryption string
	AlterID    int

	Network     string
	Security    string
	SNI         string
	Fingerprint string
	PublicKey   string
	ShortID     string
	SpiderX     string
	Path        string
	Host        string
	ServiceName string
	Authority   string
	ALPN        string
	HeaderType  string
	XHTTPMode   string
	XHTTPExtra  string
	Finalmask   string
	Hy2Obfs     string
	Hy2ObfsPass string
	Hy2UpMbps   int
	Hy2DownMbps int

	FullConfig string
}

// UserInfoUpdate carries provider quota values. Nil means "leave unchanged".
type UserInfoUpdate struct {
	Upload, Download, Total, Expire int64
}

// SubscriptionUpdate replaces all servers of one subscription and refreshes
// its metadata. Other subscriptions and their servers are untouched.
type SubscriptionUpdate struct {
	SubscriptionID string
	Source         *Subscription // original card; reject stale downloads
	ReplaceGroups  bool
	Servers        []ServerInput
	UserInfo       *UserInfoUpdate
	SupportURL     string
	WebPageURL     string
	AnnounceURL    string
	Announce       string
}

// RefreshResult summarises one applied subscription update.
type RefreshResult struct {
	SubscriptionID string
	ServersCount   int
	Added          int
	Updated        int
	Removed        int
	GroupsRemoved  int
}

// WDB is a read-write handle to the live INCY database.
type WDB struct {
	db *sql.DB
}

// OpenForWrite opens the live database for writing. Callers must ensure the
// desktop app is not running; SQLite's busy timeout is still applied.
func OpenForWrite(dbPath string) (*WDB, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA busy_timeout = 5000"); err != nil {
		db.Close()
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &WDB{db: db}, nil
}

// Close releases the database handle.
func (w *WDB) Close() error { return w.db.Close() }

// Backup writes a consistent snapshot of the database using VACUUM INTO.
func (w *WDB) Backup(dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	// Reserve the name atomically. VACUUM INTO accepts an empty file.
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("reserve backup: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	if _, err := w.db.Exec("VACUUM INTO ?", dst); err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("backup database: %w", err)
	}
	fi, err := os.Stat(dst)
	if err != nil {
		return fmt.Errorf("backup database: %w", err)
	}
	if fi.Size() == 0 {
		_ = os.Remove(dst)
		return fmt.Errorf("backup database: empty snapshot")
	}
	return nil
}

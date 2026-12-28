// Package incydb reads INCY's SQLite database (servers + subscriptions).
//
// The database lives in WAL mode and is usually held open by the running
// GUI app, so readers copy db+wal+shm into a temp directory first and open
// the copy. That sidesteps locking and WAL-recovery edge cases entirely.
package incydb

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// DB is an open (copy-backed) database handle.
type DB struct {
	db  *sql.DB
	tmp string
}

// Open copies incy.db (with WAL/SHM siblings when present) into a temp
// directory and opens it read-only. Call Close to release both.
func Open(dbPath string) (*DB, error) {
	src, err := os.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", dbPath, err)
	}
	defer src.Close()

	tmpDir, err := os.MkdirTemp("", "incy-cli-db-*")
	if err != nil {
		return nil, err
	}
	dstPath := filepath.Join(tmpDir, "incy.db")
	if err := copyFile(src, dstPath); err != nil {
		os.RemoveAll(tmpDir)
		return nil, err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sib, err := os.Open(dbPath + suffix)
		if err != nil {
			continue
		}
		_ = copyFile(sib, dstPath+suffix)
		sib.Close()
	}

	db, err := sql.Open("sqlite", dstPath)
	if err != nil {
		os.RemoveAll(tmpDir)
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		os.RemoveAll(tmpDir)
		return nil, err
	}
	return &DB{db: db, tmp: tmpDir}, nil
}

// Close releases the handle and the temp copy.
func (d *DB) Close() {
	d.db.Close()
	os.RemoveAll(d.tmp)
}

// Servers returns all servers ordered by the app's display order.
func (d *DB) Servers() ([]Server, error) {
	rows, err := d.db.Query(`
		SELECT id, name, address, port, proxyProtocol, network, security,
		       COALESCE(fullConfigJson, ''), COALESCE(subscriptionId, ''),
		       isActive, COALESCE(latency, -1), COALESCE(orderIndex, 0)
		FROM servers
		ORDER BY orderIndex ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Server
	for rows.Next() {
		var s Server
		var active int
		if err := rows.Scan(&s.ID, &s.Name, &s.Address, &s.Port, &s.Protocol,
			&s.Network, &s.Security, &s.FullConfig, &s.Subscription,
			&active, &s.Latency, &s.OrderIndex); err != nil {
			return nil, err
		}
		s.IsActive = active != 0
		out = append(out, s)
	}
	return out, rows.Err()
}

// Subscriptions returns all subscription cards.
func (d *DB) Subscriptions() ([]Subscription, error) {
	rows, err := d.db.Query(`
		SELECT id, COALESCE(customName, name), url, serversCount, isEnabled,
		       COALESCE(userInfoUpload, 0), COALESCE(userInfoDownload, 0),
		       COALESCE(userInfoTotal, 0), COALESCE(userInfoExpire, 0)
		FROM subscriptions
		ORDER BY orderIndex ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Subscription
	for rows.Next() {
		var s Subscription
		var enabled int
		if err := rows.Scan(&s.ID, &s.Name, &s.URL, &s.ServersCount, &enabled,
			&s.Upload, &s.Download, &s.Total, &s.Expire); err != nil {
			return nil, err
		}
		s.IsEnabled = enabled != 0
		out = append(out, s)
	}
	return out, rows.Err()
}

func copyFile(src *os.File, dst string) error {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, src)
	return err
}

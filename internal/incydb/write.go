package incydb

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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

type existingServer struct {
	id         string
	name       string
	address    string
	port       int
	protocol   string
	uuid       string
	password   string
	createdAt  int64
	orderIndex int64
	group      bool
}

func loadExisting(tx *sql.Tx, subID string) ([]existingServer, error) {
	rows, err := tx.Query(`
		SELECT id, name, address, port, proxyProtocol,
		       COALESCE(uuid, ''), COALESCE(password, ''),
		       COALESCE(fullConfigJson, ''), COALESCE(createdAt, 0), COALESCE(orderIndex, 0)
		FROM servers WHERE subscriptionId = ? ORDER BY orderIndex ASC`, subID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []existingServer
	for rows.Next() {
		var r existingServer
		var cfg string
		if err := rows.Scan(&r.id, &r.name, &r.address, &r.port, &r.protocol,
			&r.uuid, &r.password, &cfg, &r.createdAt, &r.orderIndex); err != nil {
			return nil, err
		}
		if cfg != "" {
			var profile struct {
				Routing struct {
					Balancers []json.RawMessage
				}
			}
			if json.Unmarshal([]byte(cfg), &profile) != nil {
				return nil, fmt.Errorf("не удалось проверить конфигурацию сервера; обнови подписку в INCY Desktop")
			}
			r.group = len(profile.Routing.Balancers) > 0
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PreviewSubscriptions exercises the same SQL on the disposable copy made by
// Open. It always rolls back, even if the caller reuses the copy afterwards.
func (d *DB) PreviewSubscriptions(updates []SubscriptionUpdate, now time.Time) ([]RefreshResult, error) {
	return applySubscriptions(d.db, updates, now, true)
}

// RefreshSubscriptions applies all updates in one transaction. Existing
// servers are matched by name/protocol/address/credentials so their IDs and
// favorites survive; unmatched old rows (including desktop balancer groups)
// are removed and new rows get fresh IDs.
func (w *WDB) RefreshSubscriptions(updates []SubscriptionUpdate, now time.Time) ([]RefreshResult, error) {
	return applySubscriptions(w.db, updates, now, false)
}

func applySubscriptions(db *sql.DB, updates []SubscriptionUpdate, now time.Time, preview bool) ([]RefreshResult, error) {
	if len(updates) == 0 {
		return nil, nil
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	serverCols, err := tableColumns(tx, "servers")
	if err != nil {
		return nil, err
	}
	subCols, err := tableColumns(tx, "subscriptions")
	if err != nil {
		return nil, err
	}

	oldBySub := make(map[string][]existingServer, len(updates))
	for _, up := range updates {
		if _, duplicate := oldBySub[up.SubscriptionID]; duplicate || up.SubscriptionID == "" || len(up.Servers) == 0 {
			return nil, fmt.Errorf("invalid or duplicate subscription update")
		}
		if s := up.Source; s != nil {
			var current bool
			err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM subscriptions WHERE id = ? AND url = ?
				AND isEnabled = ? AND COALESCE(lastUpdated, 0) = ? AND serversCount = ?)`,
				up.SubscriptionID, s.URL, s.IsEnabled, s.LastUpdated, s.ServersCount).Scan(&current)
			if err != nil {
				return nil, err
			}
			if !current || s.ID != up.SubscriptionID {
				return nil, fmt.Errorf("подписка изменилась во время загрузки; повтори обновление")
			}
		}
		old, err := loadExisting(tx, up.SubscriptionID)
		if err != nil {
			return nil, err
		}
		// Check again inside the live transaction: a group could have been
		// created after the preview, while the provider was responding.
		if !preview && !up.ReplaceGroups {
			for _, row := range old {
				if row.group {
					return nil, fmt.Errorf("для замены групп Desktop требуется --replace-groups")
				}
			}
		}
		oldBySub[up.SubscriptionID] = old
	}
	for _, up := range updates {
		if _, err := tx.Exec(`DELETE FROM servers WHERE subscriptionId = ?`, up.SubscriptionID); err != nil {
			return nil, err
		}
	}

	occupied, err := occupiedOrders(tx)
	if err != nil {
		return nil, err
	}
	maxOrder := int64(-1)
	for o := range occupied {
		if o > maxOrder {
			maxOrder = o
		}
	}

	nowMs := now.UnixMilli()
	results := make([]RefreshResult, 0, len(updates))
	appendNext := maxOrder + 1

	for _, up := range updates {
		old := oldBySub[up.SubscriptionID]
		res := RefreshResult{SubscriptionID: up.SubscriptionID, ServersCount: len(up.Servers)}
		for _, r := range old {
			if r.group {
				res.GroupsRemoved++
			}
		}

		start := appendNext
		hasOld := false
		for _, r := range old {
			if !hasOld || r.orderIndex < start {
				start = r.orderIndex
				hasOld = true
			}
		}
		if !hasOld {
			start = appendNext
		}
		if !rangeFree(occupied, start, len(up.Servers)) {
			start = appendNext
		}
		for i := 0; i < len(up.Servers); i++ {
			occupied[start+int64(i)] = true
		}
		if end := start + int64(len(up.Servers)); end > appendNext {
			appendNext = end
		}

		reused := make([]bool, len(old))
		for i, in := range up.Servers {
			id := ""
			createdAt := nowMs
			if idx := matchExisting(old, reused, in); idx >= 0 {
				reused[idx] = true
				id = old[idx].id
				createdAt = old[idx].createdAt
				res.Updated++
			} else {
				id, err = newUUID()
				if err != nil {
					return nil, err
				}
				res.Added++
			}
			if err := insertServer(tx, serverCols, in, id, createdAt, start+int64(i), up.SubscriptionID); err != nil {
				return nil, err
			}
		}
		keptOld := 0
		for _, u := range reused {
			if u {
				keptOld++
			}
		}
		res.Removed = len(old) - keptOld

		if err := updateSubscriptionMeta(tx, subCols, up, nowMs); err != nil {
			return nil, err
		}
		results = append(results, res)
	}

	if preview {
		return results, tx.Rollback()
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return results, nil
}

func matchExisting(old []existingServer, used []bool, in ServerInput) int {
	cred := in.UUID
	if cred == "" {
		cred = in.Password
	}
	key := strings.ToLower(in.Name) + "\x00" + strings.ToUpper(in.Protocol) + "\x00" +
		strings.ToLower(in.Address) + "\x00" + strconv.Itoa(in.Port) + "\x00" + cred
	// Pass 1: full identity.
	for i, r := range old {
		if used[i] || r.group {
			continue
		}
		rc := r.uuid
		if rc == "" {
			rc = r.password
		}
		rk := strings.ToLower(r.name) + "\x00" + strings.ToUpper(r.protocol) + "\x00" +
			strings.ToLower(r.address) + "\x00" + strconv.Itoa(r.port) + "\x00" + rc
		if rk == key {
			return i
		}
	}
	// Pass 2: same name and protocol.
	for i, r := range old {
		if !used[i] && !r.group &&
			strings.EqualFold(r.name, in.Name) && strings.EqualFold(r.protocol, in.Protocol) {
			return i
		}
	}
	// Pass 3: same display name.
	for i, r := range old {
		if !used[i] && !r.group && strings.EqualFold(r.name, in.Name) {
			return i
		}
	}
	return -1
}

func rangeFree(occupied map[int64]bool, start int64, n int) bool {
	if n == 0 {
		return true
	}
	for i := 0; i < n; i++ {
		if occupied[start+int64(i)] {
			return false
		}
	}
	return true
}

func occupiedOrders(tx *sql.Tx) (map[int64]bool, error) {
	rows, err := tx.Query(`SELECT COALESCE(orderIndex, 0) FROM servers`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var o int64
		if err := rows.Scan(&o); err != nil {
			return nil, err
		}
		out[o] = true
	}
	return out, rows.Err()
}

func insertServer(tx *sql.Tx, cols map[string]bool, in ServerInput, id string, createdAt, orderIndex int64, subID string) error {
	values := map[string]any{
		"id":              id,
		"name":            in.Name,
		"address":         in.Address,
		"port":            in.Port,
		"proxyProtocol":   in.Protocol,
		"uuid":            in.UUID,
		"password":        nullable(in.Password),
		"method":          nullable(in.Method),
		"flow":            nullable(in.Flow),
		"encryption":      firstNonEmpty(in.Encryption, "none"),
		"alterId":         in.AlterID,
		"network":         firstNonEmpty(in.Network, "tcp"),
		"security":        firstNonEmpty(in.Security, "none"),
		"sni":             nullable(in.SNI),
		"fingerprint":     nullable(in.Fingerprint),
		"publicKey":       nullable(in.PublicKey),
		"shortId":         nullable(in.ShortID),
		"spiderX":         nullable(in.SpiderX),
		"path":            nullable(in.Path),
		"host":            nullable(in.Host),
		"serviceName":     nullable(in.ServiceName),
		"authority":       nullable(in.Authority),
		"alpn":            nullable(in.ALPN),
		"headerType":      nullable(in.HeaderType),
		"xhttpMode":       nullable(in.XHTTPMode),
		"xhttpExtra":      nullable(in.XHTTPExtra),
		"finalmask":       nullable(in.Finalmask),
		"hy2Obfs":         nullable(in.Hy2Obfs),
		"hy2ObfsPassword": nullable(in.Hy2ObfsPass),
		"hy2UpMbps":       nullableInt(in.Hy2UpMbps),
		"hy2DownMbps":     nullableInt(in.Hy2DownMbps),
		"isActive":        0,
		"fullConfigJson":  in.FullConfig,
		"subscriptionId":  subID,
		"createdAt":       createdAt,
		"orderIndex":      orderIndex,
	}
	order := []string{
		"id", "name", "address", "port", "proxyProtocol", "uuid", "password",
		"method", "flow", "encryption", "alterId", "network", "security", "sni",
		"fingerprint", "publicKey", "shortId", "spiderX", "path", "host",
		"serviceName", "authority", "alpn", "headerType", "xhttpMode", "xhttpExtra",
		"finalmask", "hy2Obfs", "hy2ObfsPassword", "hy2UpMbps", "hy2DownMbps",
		"isActive", "fullConfigJson", "subscriptionId", "createdAt", "orderIndex",
	}
	var names []string
	var marks []string
	var args []any
	for _, col := range order {
		if !cols[col] {
			continue
		}
		names = append(names, col)
		marks = append(marks, "?")
		args = append(args, values[col])
	}
	query := "INSERT INTO servers (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
	if _, err := tx.Exec(query, args...); err != nil {
		return fmt.Errorf("insert server: %w", err)
	}
	return nil
}

func updateSubscriptionMeta(tx *sql.Tx, cols map[string]bool, up SubscriptionUpdate, nowMs int64) error {
	sets := []string{"lastUpdated = ?", "serversCount = ?"}
	args := []any{nowMs, len(up.Servers)}
	add := func(col string, v any, include bool) {
		if include && cols[col] {
			sets = append(sets, col+" = ?")
			args = append(args, v)
		}
	}
	if up.UserInfo != nil {
		add("userInfoUpload", up.UserInfo.Upload, true)
		add("userInfoDownload", up.UserInfo.Download, true)
		add("userInfoTotal", up.UserInfo.Total, true)
		add("userInfoExpire", up.UserInfo.Expire, true)
	}
	add("supportURL", up.SupportURL, up.SupportURL != "")
	add("webPageURL", up.WebPageURL, up.WebPageURL != "")
	add("announceURL", up.AnnounceURL, up.AnnounceURL != "")
	add("announce", up.Announce, up.Announce != "")
	args = append(args, up.SubscriptionID)
	res, err := tx.Exec("UPDATE subscriptions SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if err != nil {
		return fmt.Errorf("update subscription metadata: %w", err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return fmt.Errorf("subscription %s not found", up.SubscriptionID)
	}
	return nil
}

func tableColumns(tx *sql.Tx, table string) (map[string]bool, error) {
	rows, err := tx.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

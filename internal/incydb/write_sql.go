package incydb

import (
	"database/sql"
	"fmt"
	"strings"
)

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

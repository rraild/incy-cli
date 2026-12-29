package incydb

import (
	"database/sql"
	"fmt"
	"time"
)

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

	oldBySub, err := validateUpdates(tx, updates, preview)
	if err != nil {
		return nil, err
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
		start := nextServerOrder(old, occupied, appendNext, len(up.Servers))
		appendNext = max(appendNext, start+int64(len(up.Servers)))
		res, err := insertSubscriptionServers(tx, serverCols, up, old, start, nowMs)
		if err != nil {
			return nil, err
		}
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

func validateUpdates(tx *sql.Tx, updates []SubscriptionUpdate, preview bool) (map[string][]existingServer, error) {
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
	return oldBySub, nil
}

func insertSubscriptionServers(tx *sql.Tx, serverCols map[string]bool, up SubscriptionUpdate, old []existingServer, start, nowMs int64) (RefreshResult, error) {
	res := RefreshResult{SubscriptionID: up.SubscriptionID, ServersCount: len(up.Servers)}
	for _, r := range old {
		if r.group {
			res.GroupsRemoved++
		}
	}

	var err error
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
				return res, err
			}
			res.Added++
		}
		if err := insertServer(tx, serverCols, in, id, createdAt, start+int64(i), up.SubscriptionID); err != nil {
			return res, err
		}
	}
	res.Removed = len(old) - res.Updated
	return res, nil
}

// Reuse the original position if the entire replacement fits.
func nextServerOrder(old []existingServer, occupied map[int64]bool, appendNext int64, count int) int64 {
	start := appendNext
	if len(old) > 0 {
		start = old[0].orderIndex
		for _, row := range old[1:] {
			start = min(start, row.orderIndex)
		}
		if !rangeFree(occupied, start, count) {
			start = appendNext
		}
	}
	for i := range count {
		occupied[start+int64(i)] = true
	}
	return start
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

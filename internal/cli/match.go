package cli

import (
	"fmt"
	"strings"

	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
)

// matchServer resolves a user query against the server list.
// Returns the single match, or the candidate list when ambiguous.
func matchServer(servers []incydb.Server, query string) (*incydb.Server, []incydb.Server, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil, fmt.Errorf("empty query")
	}
	lq := strings.ToLower(q)

	// 1. Exact id or long id prefix.
	for i := range servers {
		if servers[i].ID == q || (len(q) >= 8 && strings.HasPrefix(servers[i].ID, lq)) {
			s := servers[i]
			return &s, nil, nil
		}
	}
	// 2. Exact name (case-insensitive).
	for i := range servers {
		if strings.EqualFold(servers[i].Name, q) {
			s := servers[i]
			return &s, nil, nil
		}
	}
	// 3. Substring in name or address.
	var candidates []incydb.Server
	for i := range servers {
		if strings.Contains(strings.ToLower(servers[i].Name), lq) ||
			strings.Contains(strings.ToLower(servers[i].Address), lq) {
			candidates = append(candidates, servers[i])
		}
	}
	switch len(candidates) {
	case 1:
		return &candidates[0], nil, nil
	case 0:
		return nil, nil, fmt.Errorf("no server matches %q", q)
	default:
		return nil, candidates, nil
	}
}

func formatCandidates(candidates []incydb.Server) string {
	var b strings.Builder
	for _, c := range candidates {
		fmt.Fprintf(&b, "  %s  (%s, %s:%d)\n", displayServerName(c.Name), c.Protocol, c.Address, c.Port)
	}
	return strings.TrimRight(b.String(), "\n")
}

// resolveServer opens the DB, resolves the query (falling back to the
// app's selected server) and returns the server plus its candidates.
func resolveServer(query string) (*incydb.Server, []incydb.Server, *incydb.DB, error) {
	db, err := openDB()
	if err != nil {
		return nil, nil, nil, err
	}
	servers, err := db.Servers()
	if err != nil {
		db.Close()
		return nil, nil, nil, err
	}
	if query == "" {
		prefs, _ := loadPrefs()
		if prefs != nil {
			sel := prefs.View().SelectedServerID
			if sel != "" {
				for i := range servers {
					if servers[i].ID == sel {
						s := servers[i]
						return &s, nil, db, nil
					}
				}
			}
		}
		return nil, nil, db, fmt.Errorf("no server query and nothing selected in the app; pass a server name")
	}
	srv, cands, err := matchServer(servers, query)
	if err != nil {
		db.Close()
		return nil, nil, nil, err
	}
	if srv == nil {
		return nil, cands, db, fmt.Errorf("several servers match %q:\n%s", query, formatCandidates(cands))
	}
	return srv, nil, db, nil
}

// portListening reports whether something listens on 127.0.0.1:port.
func portListening(port int) bool {
	return bridge.PortInUse(port)
}

package cli

import (
	"sort"
	"strings"

	"incy-cli/internal/incydb"
)

func (m *tuiModel) rows() int {
	if m.view == nil {
		return len(m.servers)
	}
	return len(m.view)
}

// rowServer maps a visible row to its index in m.servers. A nil view is
// the unfiltered identity list (used by tests and before the first rebuild).
func (m *tuiModel) rowServer(row int) (int, bool) {
	if m.view == nil {
		if row < 0 || row >= len(m.servers) {
			return 0, false
		}
		return row, true
	}
	if row < 0 || row >= len(m.view) {
		return 0, false
	}
	return m.view[row], true
}

func (m *tuiModel) selected() (int, bool) {
	return m.rowServer(m.idx)
}

func (m *tuiModel) move(d int) {
	n := m.rows()
	if n == 0 {
		return
	}
	m.idx = min(max(m.idx+d, 0), n-1)
}

func (m *tuiModel) filtered() bool {
	return m.query != "" || m.onlyFav
}

func (m *tuiModel) selectByID(id string) bool {
	if id == "" {
		return false
	}
	for row, fi := range m.view {
		if m.servers[fi].ID == id {
			m.idx = row
			return true
		}
	}
	return false
}

// rememberSelection stores the server under the cursor so that the cursor
// can return to it when an empty filter is cleared.
func (m *tuiModel) rememberSelection() {
	if fi, ok := m.selected(); ok {
		m.lastID = m.servers[fi].ID
	}
}

func (m *tuiModel) replaceServers(servers []incydb.Server) {
	// Capture the selection before the old view's indices become invalid.
	m.rememberSelection()
	m.servers = servers
	m.lat = make([]int64, len(servers))
	m.buildView()
}

// rebuildView recomputes the visible rows (favorites filter, search query,
// ping order) and keeps the cursor on the same server when it is still
// shown, so live ping results never move the selection.
func (m *tuiModel) rebuildView() {
	m.rememberSelection()
	m.buildView()
}

func (m *tuiModel) buildView() {
	tokens := strings.Fields(strings.ToLower(m.query))
	view := make([]int, 0, len(m.servers))
	for i, s := range m.servers {
		if m.onlyFav && !m.fav[s.ID] {
			continue
		}
		if len(tokens) > 0 && !serverMatches(s, tokens) {
			continue
		}
		view = append(view, i)
	}
	if m.sortPing {
		sort.SliceStable(view, func(a, b int) bool {
			la, lb := m.effectiveLatency(view[a]), m.effectiveLatency(view[b])
			ka, kb := la > 0 && la < 10000, lb > 0 && lb < 10000
			if ka != kb {
				return ka
			}
			if !ka {
				return false
			}
			return la < lb
		})
	}
	m.view = view
	if !m.selectByID(m.lastID) {
		m.idx = min(max(m.idx, 0), max(0, len(view)-1))
	}
	m.rememberSelection()
}

// serverMatches reports whether every search token occurs in the server's
// name, address, protocol or id (case-insensitive).
func serverMatches(s incydb.Server, tokens []string) bool {
	hay := strings.ToLower(s.Name + " " + s.Address + " " + s.Protocol + " " + s.ID)
	for _, t := range tokens {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

// effectiveLatency returns the latency shown for a server: a probe result
// when there is one, otherwise the value saved by the app in the database.
func (m *tuiModel) effectiveLatency(i int) int64 {
	ms := m.lat[i]
	if ms == 0 {
		ms = int64(m.servers[i].Latency)
	}
	return ms
}

func (m *tuiModel) toggleFavorite() {
	fi, ok := m.selected()
	if !ok {
		return
	}
	s := m.servers[fi]
	if m.fav == nil {
		m.fav = map[string]bool{}
	}
	if m.fav[s.ID] {
		delete(m.fav, s.ID)
		m.msg = m.tr("Убрано из избранного · ", "Removed from favorites · ") + displayServerName(s.Name)
	} else {
		m.fav[s.ID] = true
		m.msg = m.tr("В избранном · ", "Added to favorites · ") + displayServerName(s.Name)
	}
	if err := saveFavorites(m.favPath, m.fav); err != nil {
		m.msg = m.tr("Избранное: ", "Favorites: ") + err.Error()
	}
	m.rebuildView()
}

package cli

import "fmt"

// handleKey applies one key press to the model. It returns true when the
// TUI should close (q, Esc in the list, Ctrl+C).
func (m *tuiModel) handleKey(ev tuiEvent) bool {
	if ev.key == keyQuit {
		return true
	}
	if m.confirmInstall {
		m.confirmInstall = false
		if ev.key == keyEnter {
			m.manageService()
		}
		return false
	}
	if m.pickRouting {
		m.handleRoutingKey(ev.key)
		return false
	}
	if m.search {
		m.handleSearchKey(ev)
		return false
	}
	key := ev.key
	if key == keyText {
		key = normalKey(ev.r)
	}
	switch key {
	case keyEsc, keyQuit:
		return true
	case keyUp:
		m.move(-1)
	case keyDown:
		m.move(1)
	case keyEnter:
		m.toggleConnect()
	case keyPing:
		if m.results == nil && len(m.servers) > 0 {
			m.pingAll()
		}
	case keyRefresh:
		if m.results == nil {
			m.reload()
			m.refreshStatus()
		}
	case keyInstall:
		if m.canManageService() {
			m.confirmInstall = true
		}
	case keySearch:
		m.search = true
	case keyFavorite:
		m.toggleFavorite()
	case keyOnlyFavorites:
		m.onlyFav = !m.onlyFav
		m.rebuildView()
		if m.onlyFav {
			m.msg = "Только избранные · v показывает все"
		} else {
			m.msg = ""
		}
	case keySort:
		m.sortPing = !m.sortPing
		m.rebuildView()
		if m.sortPing {
			m.msg = "Сортировка: по пингу"
		} else {
			m.msg = "Сортировка: порядок базы"
		}
	case keyRouting:
		m.openRoutingPicker()
	}
	return false
}

func (m *tuiModel) handleRoutingKey(key tuiKey) {
	switch key {
	case keyUp:
		m.moveRouting(-1)
	case keyDown:
		m.moveRouting(1)
	case keyEnter:
		if m.routingPick >= 0 && m.routingPick < len(m.routingList) {
			entry := m.routingList[m.routingPick]
			m.pickRouting = false
			m.applyRouting(entry)
		}
	case keyEsc:
		m.pickRouting = false
		m.msg = ""
	}
}

func (m *tuiModel) handleSearchKey(ev tuiEvent) {
	switch ev.key {
	case keyText:
		m.query += string(ev.r)
		m.rebuildView()
	case keyBackspace:
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
		}
		m.rebuildView()
	case keyEnter:
		m.search = false
		if m.query != "" {
			m.msg = fmt.Sprintf("Фильтр «%s» · найдено %d из %d", clip(m.query, 24), len(m.view), len(m.servers))
		}
	case keyEsc:
		m.search = false
		m.query = ""
		m.rebuildView()
	case keyUp:
		m.move(-1)
	case keyDown:
		m.move(1)
	}
}

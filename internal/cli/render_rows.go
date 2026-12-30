package cli

import "fmt"

func scrollOffset(offset, cursor, count, rows int) int {
	offset = min(max(0, offset), max(0, count-rows))
	return max(cursor-rows+1, min(offset, cursor))
}

func (m *tuiModel) drawProfiles(draw func(string, string), w, rangeRows int) {
	draw(muted, m.tr(" ПРОФИЛЬ МАРШРУТИЗАЦИИ INCY", " INCY ROUTING PROFILE"))
	n := len(m.routingList)
	m.routingScroll = scrollOffset(m.routingScroll, m.routingPick, n, rangeRows)
	for j := 0; j < rangeRows; j++ {
		k := m.routingScroll + j
		if k >= n {
			draw(muted, "")
			continue
		}
		e := m.routingList[k]
		mark, style := " ", ""
		if k == m.routingPick {
			mark, style = "›", selected
		}
		line := " " + mark + " " + fit(e.Name, max(1, w-6))
		if m.routingActive(e.ID) {
			line += "  ✓"
		}
		draw(style, line)
	}
}

func (m *tuiModel) drawServers(draw func(string, string), w, rangeRows int) {
	count := m.rows()
	protoW, addrW := 0, 0
	if w >= 48 {
		protoW = 12
	}
	if w >= 78 {
		addrW = min(40, w-57)
	}
	indexW := max(2, len(fmt.Sprint(count)))
	nameW := max(1, w-indexW-13-protoW-addrW)
	row := func(mark, star, index, name, proto, addr, lat string) string {
		return mark + star + fmt.Sprintf("%*s  ", indexW, index) + fit(name, nameW) + fit(proto, protoW) + fit(addr, addrW) + fmt.Sprintf("%8s ", lat)
	}
	draw(muted, row(" ", " ", "#", m.tr("СЕРВЕР", "SERVER"), m.tr("ПРОТОКОЛ", "PROTOCOL"), m.tr("АДРЕС", "ADDRESS"), m.tr("ПИНГ", "PING")))
	for j := 0; j < rangeRows; j++ {
		rowIdx := m.scroll + j
		if rowIdx >= count {
			msg := ""
			if count == 0 && j == 0 {
				switch {
				case len(m.servers) == 0:
					msg = m.tr(" В базе INCY нет серверов", " No servers in the INCY database")
				case m.query != "":
					msg = m.tr(" Ничего не найдено · Esc в поиске сбрасывает фильтр", " No matches · Esc in search clears the filter")
				case m.onlyFav:
					msg = m.tr(" Нет избранных · f добавляет выделенный сервер", " No favorites · f adds the selected server")
				}
			}
			draw(muted, msg)
			continue
		}
		fi, _ := m.rowServer(rowIdx)
		srv := m.servers[fi]
		mark, star, style := " ", " ", ""
		if m.fav[srv.ID] {
			star = "★"
		}
		if m.connected != nil && srv.ID == m.connected.ServerID {
			mark = "●"
			style = green
		}
		if rowIdx == m.idx {
			style = selected
			if mark == " " {
				mark = "›"
			}
		}
		ms := m.effectiveLatency(fi)
		lat := "—"
		if m.probing == fi+1 {
			lat = "…"
		} else if ms > 0 && ms < 10000 {
			lat = fmt.Sprintf("%d ms", ms)
		}
		draw(style, row(mark, star, fmt.Sprint(rowIdx+1), displayServerName(srv.Name), srv.Protocol, fmt.Sprintf("%s:%d", srv.Address, srv.Port), lat))
	}
}

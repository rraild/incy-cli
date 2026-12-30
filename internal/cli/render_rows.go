package cli

import (
	"fmt"
	"net"
	"strconv"

	"incy-cli/internal/incydb"
)

func scrollOffset(offset, cursor, count, rows int) int {
	offset = min(max(0, offset), max(0, count-rows))
	return max(cursor-rows+1, min(offset, cursor))
}

func (m *tuiModel) drawProfiles(draw func(string, string), w, rangeRows int) {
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
		name := e.Name
		if e.ID == "" && w < 42 {
			name = m.tr("Правила сервера", "Server rules")
		}
		line := " " + mark + " " + fit(name, max(1, w-6))
		if m.routingActive(e.ID) {
			line += "  ✓"
		}
		draw(style, line)
	}
}

func serverAddress(s incydb.Server) string {
	if s.Address == "" || s.Port <= 0 {
		return s.Address
	}
	return net.JoinHostPort(s.Address, strconv.Itoa(s.Port))
}

func (m *tuiModel) serverRows(w, rangeRows int) uiRows {
	count := m.rows()
	m.scroll = scrollOffset(m.scroll, m.idx, count, rangeRows)
	protoW, addrW := 0, 0
	if w >= 48 {
		protoW = 12
	}
	if w >= 78 {
		addrW = min(40, w-57)
	}
	indexW := len(fmt.Sprint(count))
	pad := ""
	if w >= 40 {
		pad = " "
	} else {
		indexW = 0
	}
	nameW := w - 14 - len(pad) - protoW - addrW
	if indexW > 0 {
		nameW -= indexW + 2
	}
	cols := func(mark, index, name, proto, addr, lat string) uiLine {
		if indexW > 0 {
			index = fmt.Sprintf("%*s  ", indexW, index)
		} else {
			index = ""
		}
		row := uiLine{
			{muted, pad + mark + " "},
			{muted, index},
			{body, fit(name, nameW) + " "},
		}
		if protoW > 0 {
			row = append(row, span{muted, fit(proto, protoW-1) + " "})
		}
		if addrW > 0 {
			row = append(row, span{muted, fit(addr, addrW)})
		}
		return append(row, span{muted, fmt.Sprintf("%8s ", lat)})
	}
	ping := m.tr("Пинг", "Ping")
	if m.sortPing {
		ping += " ↑"
	}
	head := cols("   ", "#", m.tr("Название", "Name"), m.tr("Протокол", "Protocol"), m.tr("Адрес", "Address"), ping)
	for i := range head {
		head[i].style = muted
	}
	rows := uiRows{head}
	for j := 0; j < rangeRows; j++ {
		rowIdx := m.scroll + j
		if rowIdx >= count {
			rows.draw(muted, m.emptyRow(j))
			continue
		}
		fi, _ := m.rowServer(rowIdx)
		srv := m.servers[fi]
		mark, style := m.marker(srv.ID, rowIdx)
		lat, color := m.latency(fi)
		row := cols(mark, fmt.Sprint(rowIdx+1), displayServerName(srv.Name), srv.Protocol, serverAddress(srv), lat)
		row[len(row)-1].style = color
		row[0].style = style
		if rowIdx == m.idx {
			for i := range row {
				row[i].style = selectionDetail
			}
			row[0].style, row[1].style, row[2].style, row[len(row)-1].style = selected, selected, selected, selected
		}
		if style == green {
			if rowIdx == m.idx {
				row[0].style = activeSelected
			} else {
				row[2].style = green
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func (m *tuiModel) emptyRow(j int) string {
	switch {
	case j != 0 || m.rows() != 0:
		return ""
	case len(m.servers) == 0:
		return m.tr(" В базе INCY нет серверов", " No servers in the INCY database")
	case m.query != "":
		return m.tr(" Ничего не найдено · Esc в поиске сбрасывает фильтр", " No matches · Esc in search clears the filter")
	default:
		return m.tr(" Нет избранных · f добавляет выделенный сервер", " No favorites · f adds the selected server")
	}
}

func (m *tuiModel) marker(id string, row int) (string, string) {
	cursor, active, star, style := " ", " ", " ", muted
	if row == m.idx {
		cursor = "›"
	}
	if m.fav[id] {
		star, style = "★", body
	}
	if m.connected != nil && id == m.connected.ServerID {
		active, style = "●", green
	}
	return cursor + active + star, style
}

func (m *tuiModel) latency(fi int) (string, string) {
	ms := m.effectiveLatency(fi)
	if m.probing == fi+1 {
		return "…", accent
	}
	if ms <= 0 || ms >= 10000 {
		return "—", muted
	}
	color := body
	if ms >= 200 {
		color = warning
	}
	return fmt.Sprintf("%d ms", ms), color
}

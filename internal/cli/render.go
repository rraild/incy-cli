package cli

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/rivo/uniseg"
)

const (
	reset    = "\x1b[0m"
	muted    = "\x1b[90m"
	accent   = "\x1b[1;96m"
	green    = "\x1b[1;92m"
	warning  = "\x1b[93m"
	selected = "\x1b[30;106m"
)

// Treat profile names and native error messages as plain text, never VT.
func fit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	width := uniseg.StringWidth(s)
	if width <= n {
		return s + strings.Repeat(" ", n-width)
	}
	g := uniseg.NewGraphemes(s)
	end, used := 0, 0
	for g.Next() {
		if used+g.Width() >= n {
			break
		}
		used += g.Width()
		_, end = g.Positions()
	}
	return s[:end] + "…" + strings.Repeat(" ", n-used-1)
}

// clip shortens plain text to at most n terminal cells, strips control
// characters and adds an ellipsis when something was cut.
func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	if n <= 0 {
		return ""
	}
	if uniseg.StringWidth(s) <= n {
		return s
	}
	if n == 1 {
		return "…"
	}
	g := uniseg.NewGraphemes(s)
	end, used := 0, 0
	for g.Next() {
		if used+g.Width() > n-1 {
			break
		}
		used += g.Width()
		_, end = g.Positions()
	}
	return s[:end] + "…"
}

func (m *tuiModel) render() {
	w, h := termSize()
	fmt.Fprint(os.Stdout, m.frame(w, h))
}

func (m *tuiModel) frame(width, height int) string {
	// Leave the last cell unused even on terminals with immediate wrap.
	w := max(1, width-1)
	var b strings.Builder
	line := 0
	draw := func(style, s string) {
		if line >= height {
			return
		}
		line++
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2K%s%s%s", line, style, fit(s, w), reset)
	}
	if height < 6 || w < 24 {
		draw(warning, " Увеличь окно · q выход")
		return b.String() + "\x1b[J"
	}
	state, mode, color := "отключено", "PROXY", accent
	if m.tun {
		mode = "TUN"
	}
	if m.gui {
		state = "активен в GUI"
		color = warning
	}
	if st := m.connected; st != nil {
		mode = strings.ToUpper(st.Mode)
		state = "● " + st.ServerName
		color = green
		if m.missingRoutes {
			state = "нет маршрутов"
			color = warning
		}
	}
	count := m.rows()
	right := fmt.Sprintf("%d/%d ", min(m.idx+1, count), count)
	if m.filtered() {
		right = fmt.Sprintf("%d/%d из %d ", min(m.idx+1, count), count, len(m.servers))
	}
	if w >= 50 {
		extra := ""
		if m.onlyFav {
			extra += "★ "
		}
		if m.query != "" {
			extra = "«" + clip(m.query, 12) + "» " + extra
		}
		if uniseg.StringWidth(extra)+uniseg.StringWidth(right) <= w-20 {
			right = extra + right
		}
	}
	draw(color, fit(" INCY  "+mode+"  "+state, w-uniseg.StringWidth(right))+right)
	rangeRows := height - 5
	m.scroll = min(max(0, m.scroll), max(0, count-rangeRows))
	if m.idx < m.scroll {
		m.scroll = m.idx
	}
	if m.idx >= m.scroll+rangeRows {
		m.scroll = m.idx - rangeRows + 1
	}

	if m.pickRouting {
		draw(muted, " ПРОФИЛЬ МАРШРУТИЗАЦИИ INCY")
		n := len(m.routingList)
		m.routingScroll = min(max(0, m.routingScroll), max(0, n-rangeRows))
		if m.routingPick < m.routingScroll {
			m.routingScroll = m.routingPick
		}
		if m.routingPick >= m.routingScroll+rangeRows {
			m.routingScroll = m.routingPick - rangeRows + 1
		}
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
	} else {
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
		draw(muted, row(" ", " ", "#", "СЕРВЕР", "ПРОТОКОЛ", "АДРЕС", "ПИНГ"))
		for j := 0; j < rangeRows; j++ {
			rowIdx := m.scroll + j
			if rowIdx >= count {
				msg := ""
				if count == 0 && j == 0 {
					switch {
					case len(m.servers) == 0:
						msg = " В базе INCY нет серверов"
					case m.query != "":
						msg = " Ничего не найдено · Esc в поиске сбрасывает фильтр"
					case m.onlyFav:
						msg = " Нет избранных · f добавляет выделенный сервер"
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
			draw(style, row(mark, star, fmt.Sprint(rowIdx+1), srv.Name, srv.Protocol, fmt.Sprintf("%s:%d", srv.Address, srv.Port), lat))
		}
	}
	msg, style := "Выбери сервер и нажми Enter", muted
	switch {
	case m.pickRouting:
		if m.msg != "" {
			msg, style = m.msg, warning
		} else {
			msg = " Выбери профиль маршрутизации · Enter применить"
		}
	case m.search:
		msg, style = " Поиск: "+clip(m.query, max(1, w-10))+"▏", accent
		if hint := "   Enter применить · Esc сбросить"; uniseg.StringWidth(msg)+uniseg.StringWidth(hint) <= w {
			msg += hint
		}
	case m.confirmInstall:
		msg, style = "Установить службу и сохранить копию профилей INCY?", warning
		if m.serviceReady {
			msg = "Обновить профили и геоданные службы из INCY?"
		}
	case m.busy != "":
		msg, style = m.busy, warning
	case m.msg != "":
		msg, style = m.msg, warning
	case m.gui && m.connected == nil:
		msg, style = "Сначала отключи VPN в приложении INCY", warning
	case m.probing > 0:
		msg = fmt.Sprintf("Проверка задержки · %d/%d", min(m.probing, len(m.servers)), len(m.servers))
	case m.missingRoutes:
		msg, style = "Маршруты TUN потеряны. Переподключись", warning
	case m.connected != nil:
		var parts []string
		if m.speedOK {
			parts = append(parts, "↓ "+formatRate(m.speedIn)+"  ↑ "+formatRate(m.speedOut))
		}
		if d, ok := connectedDuration(m.connected.StartedAt, m.currentTime()); ok {
			parts = append(parts, "подключено "+formatDuration(d))
		}
		parts = append(parts, fmt.Sprintf("SOCKS5 %d  HTTP %d", m.connected.SocksPort, m.connected.HTTPPort))
		msg = strings.Join(parts, " · ")
	case m.tun && m.serviceReady:
		msg = "TUN для всей системы · служба IncyCliTunnel"
	case m.tun:
		msg = "TUN · i — установить службу для подключения без повторного UAC"
	}
	draw(style, " "+msg)
	routeLine := ""
	if m.routing != "" {
		routeLine = " Профиль INCY · " + m.routing
	}
	quota, quotaWarn := m.quotaInfo()
	if quota != "" {
		if routeLine != "" {
			routeLine += " · " + quota
		} else {
			routeLine = " " + quota
		}
	}
	if routeLine != "" {
		lineStyle := muted
		if quotaWarn {
			lineStyle = warning
		}
		draw(lineStyle, routeLine)
	} else {
		draw(muted, strings.Repeat("─", w))
	}
	draw(accent, m.helpLine(w))
	// An absolute position per row and no trailing LF prevent scrolling.
	return b.String() + "\x1b[J"
}

// helpLine builds the key hints, shortening them until they fit the width.
func (m *tuiModel) helpLine(w int) string {
	if m.confirmInstall {
		if m.serviceReady {
			return " Enter обновить   Esc отмена"
		}
		return " Enter установить   Esc отмена"
	}
	if m.pickRouting {
		return " Enter выбрать   Esc отмена   ↑↓ выбор"
	}
	if m.search {
		return " Enter применить   Esc сбросить   ↑↓ выбор"
	}
	action := "подключить"
	if m.connected != nil {
		action = "отключить"
		if fi, ok := m.selected(); ok && m.servers[fi].ID != m.connected.ServerID {
			action = "сменить сервер"
		}
	}
	install := ""
	if m.canManageService() {
		if m.serviceReady {
			install = "i профили"
		} else if m.canInstall() {
			install = "i служба"
		}
	}
	only, sort := "v ★фильтр", "s сорт"
	if m.onlyFav {
		only = "v все"
	}
	if m.sortPing {
		sort = "s порядок"
	}
	sets := [][]string{
		{"↑↓ выбор", "Enter " + action, "p пинг", "/ поиск", "f ★", only, sort, "t профиль", install, "r обновить", "q выход"},
		{"↑↓", "Enter " + action, "p", "/", "f", "v", "s", "t", install, "r", "q"},
		{"↑↓", "Enter", "p", "/", "f", "v", "s", "t", install, "q"},
	}
	for _, parts := range sets {
		var kept []string
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		line := " " + strings.Join(kept, "  ")
		if uniseg.StringWidth(line) <= w {
			return line
		}
	}
	return " ↑↓ Enter / f v s t p q"
}

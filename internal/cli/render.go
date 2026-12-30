package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/rivo/uniseg"
)

func (m *tuiModel) render() {
	w, h := termSize()
	fmt.Fprint(os.Stdout, m.frame(w, h))
}

func (m *tuiModel) frame(width, height int) string {
	// Leave the last cell unused even on terminals with immediate wrap.
	w := max(1, width-1)
	return m.screenRows(w, height).frame(w, height)
}

func (m *tuiModel) screenRows(w, height int) uiRows {
	if height < 6 || w < 24 {
		return uiRows{line(warning, m.tr(" Увеличь окно · q выход", " Enlarge window · q quit"))}
	}
	if m.apps != nil || m.pickRouting || m.confirmInstall {
		dw, dialog := m.dialog(w, height)
		if dw == w && len(dialog) == height {
			return dialog
		}
		// Resizing a dialog shouldn't change the list's scroll position.
		back := *m
		back.pickRouting, back.confirmInstall, back.apps = false, false, nil
		rows := back.dashboard(w, height)
		rows.overlay(w, dw, dialog)
		return rows
	}
	return m.dashboard(w, height)
}

func (m *tuiModel) dashboard(w, h int) uiRows {
	help := m.helpLines(w, min(3, h-5))
	space := h - len(help)
	var rows uiRows
	if h < 10 {
		rows = append(rows, m.header(w, m.counter(w), false))
		rows = append(rows, m.serverRows(w, space-4)...)
		rows.draw(m.statusLine(w, false))
		rows.draw(m.profileLine(w))
	} else {
		rows = m.windows(w, space, w >= 94 && h >= 20)
	}
	for _, hints := range help {
		rows = append(rows, keyHints(hints, w))
	}
	return rows
}

func (m *tuiModel) windows(w, h int, wide bool) uiRows {
	listW, listH := w, h-2
	var side uiRows
	if wide {
		sideW := min(44, max(37, w/3))
		listW -= sideW + 1
		side = m.sidebar(sideW, listH)
	} else {
		listH--
	}
	rows := uiRows{m.header(w, "", wide)}
	list := m.serverRows(listW-2, listH-3)
	list = window(listW, m.tr("Серверы", "Servers"), m.counter(listW), border, list)
	for i, panel := range side {
		list[i] = append(list[i], span{"", " "})
		list[i] = append(list[i], panel...)
	}
	rows = append(rows, list...)
	rows.draw(m.statusLine(w, wide))
	if !wide {
		rows.draw(m.profileLine(w))
	}
	return rows
}

func (m *tuiModel) header(w int, right string, wide bool) uiLine {
	state, mode, color := m.tr("○ отключено", "○ disconnected"), "Proxy", muted
	if m.tun {
		mode = "TUN"
	}
	if m.gui {
		state = m.tr("активен в GUI", "active in Desktop")
		color = warning
	}
	if st := m.connected; st != nil {
		if strings.EqualFold(st.Mode, "proxy") {
			mode = "Proxy"
		} else {
			mode = strings.ToUpper(st.Mode)
		}
		state = "● " + displayServerName(st.ServerName)
		color = green
		if m.missingRoutes {
			state = m.tr("нет маршрутов", "missing routes")
			color = warning
		}
	}
	rightStyle := muted
	if wide {
		rightStyle, right = m.profile()
		right = clip(right, w/2)
	}
	if right != "" {
		right += " "
	}
	if w < 42 {
		mode = ""
	}
	if mode != "" {
		mode += "  "
	}
	room := w - 7 - uniseg.StringWidth(mode+right)
	return uiLine{{accent, " INCY  "}, {muted, mode}, {color, fit(state, room)}, {rightStyle, right}}
}

func (m *tuiModel) counter(w int) string {
	count := m.rows()
	right := fmt.Sprintf("%d/%d", min(m.idx+1, count), count)
	if m.filtered() {
		right = fmt.Sprintf(m.tr("%d/%d из %d", "%d/%d of %d"), min(m.idx+1, count), count, len(m.servers))
	}
	if m.onlyFav {
		right = "★ " + right
	}
	if room := w - 20 - uniseg.StringWidth(right); !m.search && m.query != "" && room >= 4 {
		right = "«" + clip(m.query, min(24, room)) + "» " + right
	}
	return right
}

func (m *tuiModel) statusLine(w int, wide bool) (string, string) {
	msg, style := m.tr("Выбери сервер в списке", "Select a server from the list"), muted
	switch {
	case m.search:
		label := m.tr(" Поиск: ", " Search: ")
		return selected, label + appTail(m.query, w-uniseg.StringWidth(label)-1) + "▏"
	case m.busy != "":
		msg, style = m.busy, warning
	case m.msg != "":
		msg, style = m.msg, warning
	case m.gui && m.connected == nil:
		msg, style = m.tr("Сначала отключи VPN в приложении INCY", "Disconnect the VPN in INCY Desktop first"), warning
	case m.probing > 0:
		msg = fmt.Sprintf(m.tr("Проверка задержки · %d/%d", "Checking latency · %d/%d"), min(m.probing, len(m.servers)), len(m.servers))
	case m.missingRoutes:
		msg, style = m.tr("Маршруты TUN потеряны. Переподключись", "TUN routes lost. Reconnect"), warning
	case wide:
		msg = m.tr("› выбор    ● активный сервер    ★ избранное", "› selection    ● active server    ★ favorite")
		if m.connected != nil {
			if strings.EqualFold(m.connected.Mode, "proxy") {
				msg += m.tr("     При выходе прокси продолжит работать", "     Proxy stays on when you quit")
			} else {
				msg += m.tr("     При выходе VPN останется включён", "     VPN stays on when you quit")
			}
		}
	case m.connected != nil:
		msg = m.connectionLine(w - 1)
	case m.tun && m.serviceReady:
		msg = m.tr("TUN для всей системы · служба IncyCliTunnel", "System-wide TUN · IncyCliTunnel service")
		if w < 44 {
			msg = m.tr("TUN · служба готова", "TUN · service ready")
		}
	case m.tun:
		msg = m.tr("TUN · i — установить службу для подключения без повторного UAC", "TUN · i to install the service and avoid repeated UAC prompts")
		if w < 64 {
			msg = m.tr("i — установить службу", "i to install service")
		}
	}
	return style, " " + msg
}

// Keep the port numbers and duration intact when the terminal narrows.
func (m *tuiModel) connectionLine(w int) string {
	st := m.connected
	ports := fmt.Sprintf("SOCKS5 %d  HTTP %d", st.SocksPort, st.HTTPPort)
	var parts []string
	if m.speedOK {
		parts = append(parts, "↓ "+formatRate(m.speedIn)+"  ↑ "+formatRate(m.speedOut))
	}
	if d, ok := connectedDuration(st.StartedAt, m.currentTime()); ok {
		timer := formatDuration(d)
		label := m.tr("подключено ", "connected ")
		if uniseg.StringWidth(strings.Join(append(parts, label+timer, ports), " · ")) > w {
			label = ""
		}
		parts = append(parts, label+timer)
	}
	parts = append(parts, ports)
	for len(parts) > 1 && uniseg.StringWidth(strings.Join(parts, " · ")) > w {
		parts = parts[:len(parts)-1]
	}
	return strings.Join(parts, " · ")
}

func (m *tuiModel) profile() (string, string) {
	if m.routingErr {
		return warning, m.tr(" Ошибка профиля INCY", " INCY profile error")
	}
	if m.routing != "" {
		return muted, m.tr(" Профиль INCY · ", " INCY profile · ") + m.routing
	}
	return muted, ""
}

func (m *tuiModel) profileLine(w int) (string, string) {
	lineStyle, routeLine := m.profile()
	q := m.quota()
	if q.warn {
		lineStyle = warning
	}
	if q.traffic != "" || q.expiry != "" {
		prefix := " "
		if routeLine != "" {
			prefix = routeLine + " · "
		}
		if all := prefix + q.text(); uniseg.StringWidth(all) <= w {
			return lineStyle, all
		}
		info := q.traffic
		if info == "" || q.warn && (q.total == 0 || q.used < q.total) {
			info = q.expiry
		}
		if uniseg.StringWidth(prefix+info) <= w {
			return lineStyle, prefix + info
		}
		if routeLine == "" || q.warn && !m.routingErr {
			return lineStyle, " " + info
		}
	}
	if routeLine != "" {
		return lineStyle, routeLine
	}
	return muted, strings.Repeat("─", w)
}

// Keep each shortcut together with its label when the footer wraps.
func (m *tuiModel) helpLines(w, maxRows int) []string {
	if w < 43 && (m.confirmInstall || m.pickRouting || m.search) {
		return []string{m.tr(" Enter OK  Esc отмена", " Enter OK  Esc cancel")}
	}
	if m.confirmInstall {
		if m.serviceReady {
			return []string{m.tr(" Enter обновить   Esc отмена", " Enter refresh   Esc cancel")}
		}
		return []string{m.tr(" Enter установить   Esc отмена", " Enter install   Esc cancel")}
	}
	if m.pickRouting {
		return []string{m.tr(" Enter выбрать   Esc отмена   ↑↓ выбор", " Enter select   Esc cancel   ↑↓ move")}
	}
	if m.search {
		return []string{m.tr(" Enter применить   Esc сбросить   ↑↓ выбор", " Enter apply   Esc clear   ↑↓ move")}
	}
	action := m.tr("подключить", "connect")
	if m.connected != nil {
		action = m.tr("отключить", "disconnect")
		if fi, ok := m.selected(); ok && m.servers[fi].ID != m.connected.ServerID {
			action = m.tr("сменить сервер", "switch server")
		}
	}
	install := ""
	if m.canManageService() {
		if m.serviceReady {
			install = m.tr("i профили", "i profiles")
		} else if m.canInstall() {
			install = m.tr("i служба", "i service")
		}
	}
	fav, only, sort := m.tr("f в избранное", "f favorite"), m.tr("v фильтр", "v favorites"), m.tr("s по пингу", "s by ping")
	if fi, ok := m.selected(); ok && m.fav[m.servers[fi].ID] {
		fav = m.tr("f убрать", "f unfavorite")
	}
	if m.onlyFav {
		only = m.tr("v все", "v all")
	}
	if m.sortPing {
		sort = m.tr("s порядок", "s original")
	}
	move, ping, search := m.tr("↑↓ выбор", "↑↓ move"), m.tr("p пинг", "p ping"), m.tr("/ поиск", "/ search")
	refresh, quit := m.tr("r обновить", "r refresh"), m.tr("q выход", "q quit")
	profile, apps := m.tr("t профиль", "t profile"), m.tr("a приложения", "a apps")
	main := " " + strings.Join([]string{move, "Enter " + action, ping, search, refresh, quit, "l RU/EN"}, "  ")
	options := " " + strings.Join([]string{fav, only, sort, profile, apps}, "  ")
	if install != "" {
		options += "  " + install
	}
	if line := main + " " + options; uniseg.StringWidth(line) <= w {
		return []string{line}
	}
	if maxRows >= 2 && uniseg.StringWidth(main) <= w && uniseg.StringWidth(options) <= w {
		return []string{main, options}
	}

	// On small screens keep Enter and quit visible first. Only omit complete
	// hints when there is no space left for another row.
	first := " Enter " + action + "  " + quit
	if uniseg.StringWidth(first) > w {
		first = " Enter OK  " + quit
	}
	lines := []string{first}
	for _, hint := range []string{apps, "l RU/EN", install, search, ping, move, refresh, profile, fav, only, sort} {
		if hint == "" {
			continue
		}
		last := len(lines) - 1
		if line := lines[last] + "  " + hint; uniseg.StringWidth(line) <= w {
			lines[last] = line
		} else if len(lines) < maxRows {
			lines = append(lines, " "+hint)
		}
	}
	return lines
}

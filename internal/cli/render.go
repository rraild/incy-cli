package cli

import (
	"fmt"
	"os"
	"strings"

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
		draw(warning, m.tr(" Увеличь окно · q выход", " Enlarge window · q quit"))
		return b.String() + "\x1b[J"
	}
	if m.apps != nil {
		m.apps.draw(draw, w, height)
		return b.String() + "\x1b[J"
	}
	draw(m.header(w))
	// Reserve at least one server row even in a six-line terminal.
	help := m.helpLines(w, min(3, height-5))
	rows := height - 4 - len(help)
	m.scroll = scrollOffset(m.scroll, m.idx, m.rows(), rows)
	if m.pickRouting {
		m.drawProfiles(draw, w, rows)
	} else {
		m.drawServers(draw, w, rows)
	}
	draw(m.statusLine(w))
	draw(m.profileLine(w))
	for _, hints := range help {
		draw(accent, hints)
	}
	// An absolute position per row and no trailing LF prevent scrolling.
	return b.String() + "\x1b[J"
}

func (m *tuiModel) header(w int) (string, string) {
	state, mode, color := m.tr("отключено", "disconnected"), "PROXY", accent
	if m.tun {
		mode = "TUN"
	}
	if m.gui {
		state = m.tr("активен в GUI", "active in Desktop")
		color = warning
	}
	if st := m.connected; st != nil {
		mode = strings.ToUpper(st.Mode)
		state = "● " + displayServerName(st.ServerName)
		color = green
		if m.missingRoutes {
			state = m.tr("нет маршрутов", "missing routes")
			color = warning
		}
	}
	count := m.rows()
	right := fmt.Sprintf("%d/%d ", min(m.idx+1, count), count)
	if m.filtered() {
		right = fmt.Sprintf(m.tr("%d/%d из %d ", "%d/%d of %d "), min(m.idx+1, count), count, len(m.servers))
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
	return color, fit(" INCY  "+mode+"  "+state, w-uniseg.StringWidth(right)) + right
}

func (m *tuiModel) statusLine(w int) (string, string) {
	msg, style := m.tr("Выбери сервер и нажми Enter", "Select a server and press Enter"), muted
	switch {
	case m.pickRouting:
		if m.msg != "" {
			msg, style = m.msg, warning
		} else {
			msg = m.tr("Выбери профиль маршрутизации · Enter применить", "Select a routing profile · Enter to apply")
		}
	case m.search:
		msg, style = m.tr("Поиск: ", "Search: ")+clip(m.query, max(1, w-10))+"▏", accent
		if hint := m.tr("   Enter применить · Esc сбросить", "   Enter apply · Esc clear"); uniseg.StringWidth(msg)+uniseg.StringWidth(hint) < w {
			msg += hint
		}
	case m.confirmInstall:
		msg, style = m.tr("Установить службу и сохранить копию профилей INCY?", "Install the service and copy INCY profiles?"), warning
		if m.serviceReady {
			msg = m.tr("Обновить профили и геоданные службы из INCY?", "Refresh service profiles and geodata from INCY?")
		}
	case m.busy != "":
		msg, style = m.busy, warning
	case m.msg != "":
		msg, style = m.msg, warning
	case m.gui && m.connected == nil:
		msg, style = m.tr("Сначала отключи VPN в приложении INCY", "Disconnect the VPN in INCY Desktop first"), warning
	case m.probing > 0:
		msg = fmt.Sprintf(m.tr("Проверка задержки · %d/%d", "Checking latency · %d/%d"), min(m.probing, len(m.servers)), len(m.servers))
	case m.missingRoutes:
		msg, style = m.tr("Маршруты TUN потеряны. Переподключись", "TUN routes lost. Reconnect."), warning
	case m.connected != nil:
		var parts []string
		if m.speedOK {
			parts = append(parts, "↓ "+formatRate(m.speedIn)+"  ↑ "+formatRate(m.speedOut))
		}
		if d, ok := connectedDuration(m.connected.StartedAt, m.currentTime()); ok {
			parts = append(parts, m.tr("подключено ", "connected ")+formatDuration(d))
		}
		parts = append(parts, fmt.Sprintf("SOCKS5 %d  HTTP %d", m.connected.SocksPort, m.connected.HTTPPort))
		msg = strings.Join(parts, " · ")
	case m.tun && m.serviceReady:
		msg = m.tr("TUN для всей системы · служба IncyCliTunnel", "System-wide TUN · IncyCliTunnel service")
	case m.tun:
		msg = m.tr("TUN · i — установить службу для подключения без повторного UAC", "TUN · i to install the service and avoid repeated UAC prompts")
	}
	return style, " " + msg
}

func (m *tuiModel) profileLine(w int) (string, string) {
	routeLine := ""
	if m.routing != "" {
		routeLine = m.tr(" Профиль INCY · ", " INCY profile · ") + m.routing
		if m.routingErr {
			routeLine = m.tr(" Ошибка профиля INCY", " INCY profile error")
		}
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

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
		draw(warning, " Увеличь окно · q выход")
		return b.String() + "\x1b[J"
	}
	draw(m.header(w))
	rows := height - 5
	m.scroll = scrollOffset(m.scroll, m.idx, m.rows(), rows)
	if m.pickRouting {
		m.drawProfiles(draw, w, rows)
	} else {
		m.drawServers(draw, w, rows)
	}
	draw(m.statusLine(w))
	draw(m.profileLine(w))
	draw(accent, m.helpLine(w))
	// An absolute position per row and no trailing LF prevent scrolling.
	return b.String() + "\x1b[J"
}

func (m *tuiModel) header(w int) (string, string) {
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
		state = "● " + displayServerName(st.ServerName)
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
	return color, fit(" INCY  "+mode+"  "+state, w-uniseg.StringWidth(right)) + right
}

func (m *tuiModel) statusLine(w int) (string, string) {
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
	return style, " " + msg
}

func (m *tuiModel) profileLine(w int) (string, string) {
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
		return lineStyle, routeLine
	}
	return muted, strings.Repeat("─", w)
}

// helpLine builds the key hints, shortening them until they fit the width.
func (m *tuiModel) helpLine(w int) string {
	if w < 43 && (m.confirmInstall || m.pickRouting || m.search) {
		return " Enter OK  Esc отмена"
	}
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
	fav, only, sort := "f в избранное", "v фильтр", "s сорт"
	if fi, ok := m.selected(); ok && m.fav[m.servers[fi].ID] {
		fav = "f убрать"
	}
	if m.onlyFav {
		only = "v все"
	}
	if m.sortPing {
		sort = "s порядок"
	}
	sets := [][]string{
		{"↑↓ выбор", "Enter " + action, "p пинг", "/ поиск", fav, only, sort, "t профиль", install, "r обновить", "q выход"},
		{"↑↓", "Enter " + action, "p", "/ поиск", "f избр.", only, "s", "t", install, "r", "q выход"},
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
	return " ↑↓  Enter  /  f  v  q"
}

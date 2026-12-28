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
	count := len(m.servers)
	pos := fmt.Sprintf("%d/%d ", min(m.idx+1, count), count)
	draw(color, fit(" INCY  "+mode+"  "+state, w-len(pos))+pos)
	rangeRows := height - 5
	m.scroll = min(max(0, m.scroll), max(0, count-rangeRows))
	if m.idx < m.scroll {
		m.scroll = m.idx
	}
	if m.idx >= m.scroll+rangeRows {
		m.scroll = m.idx - rangeRows + 1
	}

	protoW, addrW := 0, 0
	if w >= 48 {
		protoW = 12
	}
	if w >= 78 {
		addrW = min(40, w-57)
	}
	indexW := max(2, len(fmt.Sprint(count)))
	nameW := w - indexW - 12 - protoW - addrW
	row := func(mark, index, name, proto, addr, lat string) string {
		return mark + fmt.Sprintf("%*s  ", indexW, index) + fit(name, nameW) + fit(proto, protoW) + fit(addr, addrW) + fmt.Sprintf("%8s ", lat)
	}
	draw(muted, row(" ", "#", "СЕРВЕР", "ПРОТОКОЛ", "АДРЕС", "ПИНГ"))
	for j := 0; j < rangeRows; j++ {
		i := m.scroll + j
		if i >= count {
			msg := ""
			if count == 0 && j == 0 {
				msg = " В базе INCY нет серверов"
			}
			draw(muted, msg)
			continue
		}
		srv := m.servers[i]
		mark, style := " ", ""
		if m.connected != nil && srv.ID == m.connected.ServerID {
			mark = "●"
			style = green
		}
		if i == m.idx {
			style = selected
			if mark == " " {
				mark = "›"
			}
		}
		ms := m.lat[i]
		if ms == 0 {
			ms = int64(srv.Latency)
		}
		lat := "—"
		if m.probing == i+1 {
			lat = "…"
		} else if ms > 0 && ms < 10000 {
			lat = fmt.Sprintf("%d ms", ms)
		}
		draw(style, row(mark, fmt.Sprint(i+1), srv.Name, srv.Protocol, fmt.Sprintf("%s:%d", srv.Address, srv.Port), lat))
	}
	msg, style := "Выбери сервер и нажми Enter", muted
	switch {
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
		msg = fmt.Sprintf("Проверка задержки · %d/%d", m.probing, count)
	case m.missingRoutes:
		msg, style = "Маршруты TUN потеряны. Переподключись", warning
	case m.connected != nil:
		msg = fmt.Sprintf("127.0.0.1  SOCKS5 %d  HTTP %d  ·  q оставит VPN включённым", m.connected.SocksPort, m.connected.HTTPPort)
	case m.tun && m.serviceReady:
		msg = "TUN для всей системы · служба IncyCliTunnel"
	case m.tun:
		msg = "TUN · i — установить службу для подключений без повторного UAC"
	}
	draw(style, " "+msg)
	if m.routing != "" {
		draw(muted, " Профиль INCY · "+m.routing)
	} else {
		draw(muted, strings.Repeat("─", w))
	}
	action := "подключить"
	if m.connected != nil {
		action = "отключить"
		if count > 0 && m.servers[m.idx].ID != m.connected.ServerID {
			action = "сменить сервер"
		}
	}
	keys := " ↑↓ выбор   Enter " + action + "   p пинг   r обновить   q выход"
	if uniseg.StringWidth(keys) > w {
		keys = " ↑↓  Enter " + action + "  p  r  q выход"
	}
	if uniseg.StringWidth(keys) > w {
		keys = " ↑↓  Enter  p  r  q"
	}
	if m.canInstall() {
		if uniseg.StringWidth(keys)+12 <= w {
			keys += "   i служба"
		} else {
			keys = " ↑↓  Enter  i служба  p  r  q"
		}
		if uniseg.StringWidth(keys) > w {
			keys = " ↑↓  Enter  i  p  r  q"
		}
	}
	if m.canManageService() && m.serviceReady {
		keys = " ↑↓ выбор   Enter подключить   i профили   p пинг   r обновить   q выход"
		if uniseg.StringWidth(keys) > w {
			keys = " ↑↓  Enter  i профили  p  r  q"
		}
		if uniseg.StringWidth(keys) > w {
			keys = " ↑↓  Enter  i  p  r  q"
		}
	}
	if m.confirmInstall {
		keys = " Enter установить   Esc отмена"
		if m.serviceReady {
			keys = " Enter обновить   Esc отмена"
		}
	}
	draw(accent, keys)
	// An absolute position per row and no trailing LF prevent scrolling.
	return b.String() + "\x1b[J"
}

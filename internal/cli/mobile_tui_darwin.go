package cli

import (
	"fmt"
	"strings"
	"time"
)

type mobileView struct {
	language
	vpn              mobileVPN
	servers          []mobileShortcut
	catalog          []mobileServer
	row, scroll      int
	confirm          bool
	message, problem string
}

func (m *mobileView) refresh(run mobileRunner) {
	v, err := run.status()
	if m.vpn.id != v.id || m.vpn.state != v.state {
		m.confirm = false
		m.message = ""
	}
	m.vpn, m.problem = v, ""
	if err != nil {
		m.problem = err.Error()
	}
}

func (m *mobileView) reload(run mobileRunner) {
	var cursor string
	if s, ok := m.serverRow(); ok {
		cursor = s.id
	}
	initial := m.catalog == nil
	m.confirm, m.row, m.message = false, 0, ""
	m.refresh(run)
	m.servers, _ = run.listShortcuts(false)
	var err error
	m.catalog, err = mobileServers()
	if err != nil {
		m.message = m.tr("Список недоступен · o открыть INCY · r обновить", "List unavailable · o open INCY · r refresh")
	} else {
		for i, s := range m.catalog {
			if initial && s.Selected || cursor != "" && cursor == s.id {
				m.row = 1 + len(m.servers) + i
				break
			}
		}
	}
}

func (m *mobileView) serverRow() (mobileServer, bool) {
	i := m.row - 1 - len(m.servers)
	if i < 0 || i >= len(m.catalog) {
		return mobileServer{}, false
	}
	return m.catalog[i], true
}

func (m *mobileView) frame(width, height int) string {
	var b strings.Builder
	w := max(1, width-1)
	line := 0
	draw := func(color, text string) {
		if line >= height {
			return
		}
		line++
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2K%s%s%s", line, color, fit(text, w), reset)
	}
	if height < 6 || w < 24 {
		draw(warning, m.tr(" INCY · q выход", " INCY · q quit"))
		return b.String() + "\x1b[J"
	}
	state, color := m.vpn.state, accent
	if state == "Connected" {
		color = green
	}
	if state == "" {
		state, color = m.tr("Нет профиля", "No profile"), warning
	}
	draw(color, fmt.Sprintf(m.tr(" INCY mobile · %s · Серверов: %d · * выбран", " INCY mobile · %s · Servers: %d · * selected"), state, len(m.catalog)))
	traffic := m.tr(" Системный VPN macOS", " macOS system VPN")
	if m.vpn.stats {
		traffic = " ↓ " + formatBytes(m.vpn.in) + "   ↑ " + formatBytes(m.vpn.out)
	}
	draw(muted, traffic)
	rows := height - 4
	m.scroll = scrollOffset(m.scroll, m.row, len(m.servers)+len(m.catalog)+1, rows)
	for i := m.scroll; i < m.scroll+rows; i++ {
		text, style := "", ""
		switch {
		case i == 0:
			text = m.tr("Управление VPN · текущий сервер", "VPN controls · current server")
		case i <= len(m.servers):
			text = m.tr("Команда: ", "Shortcut: ") + m.servers[i-1].label()
		case i < len(m.servers)+1+len(m.catalog):
			idx := i - len(m.servers) - 1
			text = m.catalog[idx].line(idx, w-2)
			if m.catalog[idx].Selected {
				style = accent
			}
		}
		if i == m.row {
			style = selected
		}
		draw(style, "  "+text)
	}
	action := m.tr("подключить VPN", "connect VPN")
	if s, ok := m.serverRow(); ok {
		action = m.tr("подключить · ", "connect · ") + displayServerName(s.Name)
	} else if m.row > 0 {
		action = m.tr("запустить команду", "run shortcut")
	} else if m.vpn.state == "Connected" {
		action = m.tr("отключить VPN", "disconnect VPN")
	}
	switch {
	case m.problem != "":
		draw(warning, " "+m.problem)
	case m.confirm:
		draw(warning, " Enter: "+action+m.tr("?  Esc отмена", "?  Esc cancel"))
	case m.message != "":
		draw(warning, " "+m.message)
	default:
		draw(accent, " Enter: "+action)
	}
	if m.confirm {
		draw(muted, m.tr(" Esc отмена · q выход", " Esc cancel · q quit"))
	} else if w < 54 {
		draw(muted, m.tr(" q выход  l RU/EN  ↑↓", " q quit  l RU/EN  ↑↓"))
	} else {
		draw(muted, m.tr(" q выход · o INCY · r обновить · ↑↓ выбор · l RU/EN", " q quit · o INCY · r refresh · ↑↓ move · l RU/EN"))
	}
	return b.String() + "\x1b[J"
}

func (m *mobileView) openApp(run mobileRunner) {
	m.message = m.tr("Выбери сервер в окне INCY", "Select a server in INCY")
	if err := run.openApp(); err != nil {
		m.message = err.Error()
	}
}

func (m *mobileView) handle(run mobileRunner, ev tuiEvent) bool {
	key := ev.key
	if key == keyText {
		key = normalKey(ev.r)
	}
	if key == keyQuit {
		return true
	}
	if m.confirm {
		m.confirm = false
		if key != keyEnter {
			return false
		}
		var selection mobileShortcut
		if m.row > 0 {
			selection = m.servers[m.row-1]
		}
		_, err := run.change(m.row > 0 || m.vpn.state == "Disconnected", selection, m.vpn.id)
		m.message = m.tr("Запрос отправлен в macOS", "Request sent to macOS")
		if err != nil {
			m.message = err.Error()
		}
		m.refresh(run)
		return false
	}
	m.message = ""
	switch key {
	case keyEsc:
		return true
	case keyLanguage:
		m.message = m.toggleLanguage(tuiStorePath())
	case keyUp:
		m.row = max(0, m.row-1)
	case keyDown:
		m.row = min(len(m.servers)+len(m.catalog), m.row+1)
	case keyRefresh:
		m.reload(run)
	case keyEnter:
		if s, ok := m.serverRow(); ok {
			err := run.connectMobile(m.vpn.id, s)
			m.reload(run)
			if err != nil {
				m.message = err.Error()
			} else {
				m.message = m.tr("Подключено · ", "Connected · ") + displayServerName(s.Name)
			}
			return false
		}
		m.confirm = m.vpn.id != "" && (m.vpn.state == "Connected" || m.vpn.state == "Disconnected")
	default:
		if ev.key == keyText && shortcutRune(ev.r) == 'o' {
			m.openApp(run)
		}
	}
	return false
}

func (run mobileRunner) tui() (int, error) {
	if !isTTY() {
		return 1, fmt.Errorf("mobile tui needs a terminal; use mobile status")
	}
	session, err := beginSession()
	if err != nil {
		return 1, err
	}
	defer session.Close()
	m := mobileView{language: loadLanguage(tuiStorePath())}
	m.reload(run)
	restore, err := rawMode()
	if err != nil {
		return 1, err
	}
	defer startAutoUpdate()()
	defer restore()
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[2J")
	defer fmt.Print("\x1b[0m\x1b[?25h\x1b[?1049l")
	keys := sessionKeys(session, keyEvents())
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		w, h := termSize()
		fmt.Print(m.frame(w, h))
		select {
		case <-tick.C:
			m.refresh(run)
		case batch, ok := <-keys:
			if !ok {
				return 0, nil
			}
			for _, ev := range batch {
				if ev.key == keyEnter && (w < 25 || h < 6) {
					continue
				}
				if s, ok := m.serverRow(); ok && ev.key == keyEnter {
					m.message = m.tr("Подключение · ", "Connecting · ") + displayServerName(s.Name)
					fmt.Print(m.frame(w, h))
				}
				if m.handle(run, ev) {
					return 0, nil
				}
				// Confirmation must be a separate keypress after redraw.
				if m.confirm {
					break
				}
			}
		}
	}
}

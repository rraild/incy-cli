package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"incy-cli/internal/paths"
)

const gatewayLoopback = "127.0.0.1:18081"

// Detect the layout from examples/gateway without reading credentials.
func defaultGateway() string {
	if os.Getenv("INCY_DATA_DIR") != "" || os.Getenv("INCY_PREFS_DIR") != "" || os.Getenv("INCY_CORE_DIR") != "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return ""
	}
	config, err := os.Lstat(filepath.Join(home, ".config", "incy-gateway", "server.json"))
	if err != nil || !config.Mode().IsRegular() || config.Mode().Perm()&0077 != 0 {
		return ""
	}
	if _, err := os.Stat(paths.Detect().DBPath()); !os.IsNotExist(err) {
		return ""
	}
	return filepath.Join(home, ".local", "state", "incy-gateway", "socket", "proxy.sock")
}

type gatewayHealth struct{ socket, relay bool }

func probeGateway(socket string) gatewayHealth {
	return gatewayHealth{socket: checkSOCKS("unix", socket) == nil, relay: checkSOCKS("tcp4", gatewayLoopback) == nil}
}

func (l language) gatewayMark(ok bool) string {
	if ok {
		return "OK"
	}
	return l.tr("недоступен", "unavailable")
}

func gatewayStatus(socket string, showIP bool) (string, error) {
	h := probeGateway(socket)
	m, err := readGatewayMenu()
	if err != nil {
		return "", err
	}
	p := m.list[m.current]
	fmt.Printf("INCY gateway · %s · %s\n  SOCKS5 · Unix: %s\n  %s: %s\n", displayServerName(p.Name), p.protocol(), m.gatewayMark(h.socket), gatewayLoopback, m.gatewayMark(h.relay))
	if showIP && (!h.socket || !h.relay) {
		return "", errors.New("gateway or local relay unavailable; cannot check public IP")
	}
	return "http://" + gatewayLoopback, nil
}

func gatewayList(socket string, asJSON bool) (int, error) {
	active := checkSOCKS("unix", socket) == nil
	m, err := readGatewayMenu()
	if err != nil {
		return 1, err
	}
	var rows []map[string]any
	for i, p := range m.list {
		if asJSON {
			rows = append(rows, map[string]any{"id": p.id(), "name": p.Name, "protocol": p.protocol(), "active": active && i == m.current, "selected": i == m.current})
		} else {
			fmt.Println(m.label(i))
		}
	}
	if asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(rows); err != nil {
			return 1, err
		}
	}
	return 0, nil
}

func (m gatewayMenu) label(i int) string {
	p := m.list[i]
	mark := " "
	if i == m.current {
		mark = "*"
	}
	proto := p.protocol()
	if len(p.Members) > 1 {
		proto = fmt.Sprintf("auto ×%d", len(p.Members))
	}
	return fmt.Sprintf(" %s %2d  %-9s %s", mark, i+1, proto, displayServerName(p.Name))
}

func (m *gatewayMenu) frame(h gatewayHealth, w, height int) string {
	var out uiRows
	if w < 24 || height < 6 {
		out.draw(warning, m.tr(" INCY · q выход", " INCY · q quit"))
	} else {
		out = append(out, uiLine{{accent, " INCY gateway  "}, {muted, fmt.Sprintf(m.tr("%d/%d · * выбран", "%d/%d · * selected"), min(m.cursor+1, len(m.list)), len(m.list))}})
		status := func(label string, ok bool) {
			style := warning
			if ok {
				style = green
			}
			out.draw(style, " "+label+": "+m.gatewayMark(ok))
		}
		status(m.tr("Шлюз SOCKS5", "SOCKS5 gateway"), h.socket)
		status(gatewayLoopback, h.relay)
		rows := height - 5
		m.scroll = scrollOffset(m.scroll, m.cursor, len(m.list), rows)
		for i := m.scroll; i < m.scroll+rows; i++ {
			if i >= len(m.list) {
				out = append(out, nil)
				continue
			}
			style, cursor := body, " "
			if i == m.current {
				style = green
			}
			if i == m.cursor {
				style, cursor = selected, "›"
			}
			out.draw(style, cursor+m.label(i))
		}
		if m.notice != "" {
			out.draw(warning, " "+m.notice)
		} else {
			out.draw(muted, m.tr(" Смена сервера прервёт текущие соединения приложений", " Switching servers interrupts active connections"))
		}
		hint := m.tr(" ↑↓ выбор  Enter подключить  r обновить  q/Esc выход  l RU/EN", " ↑↓ move  Enter connect  r refresh  q/Esc quit  l RU/EN")
		if w < 67 {
			hint = m.tr(" Enter OK  q выход", " Enter OK  q quit")
			if w >= 38 {
				hint += "  l RU/EN  ↑↓"
			}
		}
		out = append(out, keyHints(hint, w-1))
	}
	return out.frame(max(1, w-1), height)
}

func gatewayTUI(socket string) (int, error) {
	if !isTTY() {
		return 1, errors.New("gateway tui needs a terminal; use incy-cli status")
	}
	session, err := beginSession()
	if err != nil {
		return 1, err
	}
	defer session.Close()
	m, err := readGatewayMenu()
	if err != nil {
		return 1, err
	}
	restore, err := rawMode()
	if err != nil {
		return 1, err
	}
	defer startAutoUpdate()()
	defer restore()
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[2J")
	defer fmt.Print("\x1b[0m\x1b[?25h\x1b[?1049l")
	keys := sessionKeys(session, keyEvents())
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	h := probeGateway(socket)
	draw := func() { w, height := termSize(); fmt.Print(m.frame(h, w, height)) }
	var result chan error
	for {
		draw()
		select {
		case err := <-result:
			result = nil
			if err != nil {
				m.notice = err.Error()
			} else {
				m.current = m.cursor
				m.notice = m.tr("Подключено: ", "Connected: ") + displayServerName(m.list[m.current].Name)
			}
			h = probeGateway(socket)
		case <-tick.C:
			if result == nil {
				h = probeGateway(socket)
			}
		case batch, ok := <-keys:
			if !ok {
				if result != nil {
					return gatewayExit(<-result)
				}
				return 0, nil
			}
			for _, e := range batch {
				if result != nil {
					break
				}
				key := e.key
				if key == keyText {
					key = normalKey(e.r)
				}
				switch key {
				case keyQuit, keyEsc:
					return 0, nil
				case keyLanguage:
					m.notice = m.toggleLanguage(tuiStorePath())
				case keyUp:
					m.cursor = max(0, m.cursor-1)
					m.notice = ""
				case keyDown:
					m.cursor = min(len(m.list)-1, m.cursor+1)
					m.notice = ""
				case keyRefresh:
					fresh, err := readGatewayMenu()
					if err != nil {
						m.notice = err.Error()
					} else {
						m = fresh
					}
					h = probeGateway(socket)
				case keyEnter:
					m.notice = m.tr("Проверка и подключение…", "Checking and connecting…")
					result = make(chan error, 1)
					go func(p gatewayProfile, done chan<- error) { done <- switchGateway(socket, p) }(m.list[m.cursor], result)
				}
			}
		}
	}
}

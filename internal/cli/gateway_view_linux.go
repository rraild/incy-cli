package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func gatewayMark(ok bool) string {
	if ok {
		return "OK"
	}
	return "недоступен"
}

func gatewayStatus(socket string, showIP bool) (string, error) {
	h := probeGateway(socket)
	m, err := readGatewayMenu()
	if err != nil {
		return "", err
	}
	p := m.list[m.current]
	fmt.Printf("INCY gateway · %s · %s\n  SOCKS5 · Unix: %s\n  %s: %s\n", displayServerName(p.Name), p.protocol(), gatewayMark(h.socket), gatewayLoopback, gatewayMark(h.relay))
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
	var b strings.Builder
	row := 0
	line := func(style, text string) {
		if row >= height {
			return
		}
		row++
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2K%s%s%s", row, style, fit(text, w-1), reset)
	}
	if w < 24 || height < 6 {
		line(warning, " INCY · q выход")
	} else {
		line(accent, fmt.Sprintf(" INCY gateway · %d/%d · * выбран", m.cursor+1, len(m.list)))
		status := func(label string, ok bool) {
			style := warning
			if ok {
				style = green
			}
			line(style, " "+label+": "+gatewayMark(ok))
		}
		status("Шлюз SOCKS5", h.socket)
		status(gatewayLoopback, h.relay)
		rows := height - 5
		m.scroll = scrollOffset(m.scroll, m.cursor, len(m.list), rows)
		for i := m.scroll; i < min(m.scroll+rows, len(m.list)); i++ {
			style := ""
			if i == m.current {
				style = green
			}
			if i == m.cursor {
				style = selected
			}
			line(style, m.label(i))
		}
		if m.notice != "" {
			line(warning, " "+m.notice)
		} else {
			line(muted, " Смена сервера прервёт текущие соединения приложений")
		}
		line(accent, " ↑↓ выбор · Enter подключить · r обновить · q/Esc выход")
	}
	return b.String() + "\x1b[J"
}

func gatewayTUI(socket string) (int, error) {
	if !isTTY() {
		return 1, errors.New("gateway tui needs a terminal; use incy-cli status")
	}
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
	keys := keyEvents()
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
				m.notice = "Подключено: " + displayServerName(m.list[m.current].Name)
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
					m.notice = "Проверка и подключение…"
					result = make(chan error, 1)
					go func(p gatewayProfile, done chan<- error) { done <- switchGateway(socket, p) }(m.list[m.cursor], result)
				}
			}
		}
	}
}

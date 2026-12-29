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
	fmt.Printf("INCY gateway · Hysteria2\n  SOCKS5 · Unix: %s\n  %s: %s\n", gatewayMark(h.socket), gatewayLoopback, gatewayMark(h.relay))
	if showIP && (!h.socket || !h.relay) {
		return "", errors.New("gateway or local relay unavailable; cannot check public IP")
	}
	return "http://" + gatewayLoopback, nil
}

func gatewayList(socket string, asJSON bool) (int, error) {
	active := checkSOCKS("unix", socket) == nil
	if asJSON {
		row := map[string]any{"id": "gateway", "name": "INCY gateway", "protocol": "hysteria2", "active": active, "selected": true}
		if err := json.NewEncoder(os.Stdout).Encode([]any{row}); err != nil {
			return 1, err
		}
	} else {
		fmt.Printf("1  INCY gateway · Hysteria2 · SOCKS5: %s\n", gatewayMark(active))
	}
	return 0, nil
}

func (h gatewayHealth) frame(w, height int) string {
	var b strings.Builder
	row := 0
	line := func(style, text string) {
		if row >= height {
			return
		}
		row++
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2K%s%s%s", row, style, fit(text, w-1), reset)
	}
	if w < 24 || height < 5 {
		line(warning, " INCY · q выход")
	} else {
		line(accent, " INCY gateway · Hysteria2")
		status := func(label string, ok bool) {
			style := warning
			if ok {
				style = green
			}
			line(style, " "+label+": "+gatewayMark(ok))
		}
		status("Шлюз SOCKS5", h.socket)
		status(gatewayLoopback, h.relay)
		if height >= 7 {
			line(muted, " Проверка локальных подключений без запроса к провайдеру")
			line(muted, " Один сервер · управление через incy-gateway.service")
		}
		line(accent, " r / Enter · обновить")
		line(muted, " q / Esc · выход")
	}
	return b.String() + "\x1b[J"
}

func gatewayTUI(socket string) (int, error) {
	if !isTTY() {
		return 1, errors.New("gateway tui needs a terminal; use incy-cli status")
	}
	restore, err := rawMode()
	if err != nil {
		return 1, err
	}
	defer restore()
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[2J")
	defer fmt.Print("\x1b[0m\x1b[?25h\x1b[?1049l")
	keys := keyEvents()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	refresh := true
	for {
		if refresh {
			fmt.Print(probeGateway(socket).frame(termSize()))
		}
		refresh = false
		select {
		case <-tick.C:
			refresh = true
		case batch, ok := <-keys:
			if !ok {
				return 0, nil
			}
			for _, e := range batch {
				key := e.key
				if key == keyText {
					key = normalKey(e.r)
				}
				switch key {
				case keyQuit, keyEsc:
					return 0, nil
				case keyEnter, keyRefresh:
					refresh = true
				}
			}
		}
	}
}

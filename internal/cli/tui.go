package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
)

// tuiKey is one logical key press.
type tuiKey int

const (
	keyQuit tuiKey = iota
	keyUp
	keyDown
	keyEnter
	keyPing
	keyRefresh
	keyInstall
	keyIgnore
)

// tuiModel is the interactive server picker's state.
type tuiModel struct {
	servers                      []incydb.Server
	idx                          int     // cursor
	scroll                       int     // first visible row
	lat                          []int64 // 0: from database, -1: failed probe
	connected                    *bridge.Status
	routing, msg, busy, testURL  string
	tun, gui, missingRoutes      bool
	serviceReady, confirmInstall bool
	probing                      int // one-based, zero when idle
	results                      chan pingResult
}

type pingResult struct {
	index int
	ms    int64
	err   error
}

// cmdTUI runs the interactive server picker: arrows to move, Enter to
// connect/disconnect, p to ping everything, q to quit.
func cmdTUI(args []string) (int, error) {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	proxy := fs.Bool("proxy", false, "local SOCKS5 + HTTP only")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	m, err := newTUI()
	if err != nil {
		return 1, err
	}
	m.tun = bridge.DefaultTUN && !*proxy

	restore, err := rawMode()
	if err != nil {
		return 1, err
	}
	defer restore()
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[2J")
	defer fmt.Print("\x1b[0m\x1b[?25h\x1b[?1049l")

	keys := make(chan []tuiKey)
	go func() {
		defer close(keys)
		for {
			ks := readKeys()
			if ks == nil {
				return
			}
			keys <- ks
		}
	}()
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	w, h := termSize()
	m.refreshStatus()
	m.render()
	for {
		select {
		case <-tick.C:
			nw, nh := termSize()
			changed := m.refreshStatus()
			if !changed && w == nw && h == nh {
				continue
			}
			w, h = nw, nh
		case result, ok := <-m.results:
			if !ok {
				m.results = nil
				m.probing = 0
				break
			}
			if result.err != nil {
				m.msg = "Ping: " + result.err.Error()
				continue
			}
			m.lat[result.index] = result.ms
			m.probing = result.index + 2
			if m.probing > len(m.servers) {
				m.probing = 0
			}
		case batch, open := <-keys:
			if !open {
				return 0, nil
			}
			for _, k := range batch {
				if m.confirmInstall {
					m.confirmInstall = false
					if k == keyEnter {
						action := "install"
						m.busy = "Установка службы…"
						if m.serviceReady {
							action = "refresh"
							m.busy = "Обновление профилей…"
						}
						m.render()
						err := bridge.ServiceCommand(action, io.Discard)
						m.busy = ""
						m.refreshStatus()
						if err != nil {
							m.msg = err.Error()
						} else {
							m.loadRouting()
							m.msg = "Служба готова · выбери сервер и нажми Enter"
						}
					}
					continue
				}
				switch k {
				case keyInstall:
					if m.canManageService() {
						m.confirmInstall = true
					}
				case keyQuit:
					return 0, nil
				case keyUp:
					if m.idx > 0 {
						m.idx--
					}
				case keyDown:
					if m.idx < len(m.servers)-1 {
						m.idx++
					}
				case keyEnter:
					m.toggleConnect()
				case keyPing:
					if m.results == nil && len(m.servers) > 0 {
						m.pingAll()
					}
				case keyRefresh:
					if m.results == nil {
						m.reload()
						m.refreshStatus()
					}
				}
			}
		}
		m.render()
	}
}

func (m *tuiModel) canInstall() bool {
	return !m.serviceReady && m.canManageService()
}
func (m *tuiModel) canManageService() bool {
	return m.tun && m.connected == nil && len(m.servers) > 0
}

func (m *tuiModel) refreshStatus() bool {
	installed := m.tun && bridge.ServiceInstalled()
	st := bridge.ReadStatus()
	gui := m.tun && bridge.AdapterUp("tun_incy")
	missing := st != nil && st.Mode == "tun" && !bridge.TUNReady()
	changed := installed != m.serviceReady || gui != m.gui || missing != m.missingRoutes || (st == nil) != (m.connected == nil) || st != nil && m.connected != nil && (st.Token != m.connected.Token || st.PID != m.connected.PID)
	m.connected, m.gui, m.missingRoutes = st, gui, missing
	m.serviceReady = installed
	if !m.canManageService() {
		m.confirmInstall = false
	}
	if changed {
		m.msg = ""
	}
	return changed
}

func newTUI() (*tuiModel, error) {
	db, err := openDB()
	if err != nil {
		return nil, err
	}
	servers, err := db.Servers()
	db.Close()
	if err != nil {
		return nil, err
	}
	m := &tuiModel{
		servers: servers,
		lat:     make([]int64, len(servers)),
		testURL: "https://www.gstatic.com/generate_204",
	}
	if p, err := loadPrefs(); err == nil {
		if u := p.View().PingTestURL; u != "" {
			m.testURL = u
		}
		if sel := p.View().SelectedServerID; sel != "" {
			for i := range m.servers {
				if m.servers[i].ID == sel {
					m.idx = i
				}
			}
		}
	}
	m.loadRouting()
	m.connected = bridge.ReadStatus()
	if m.connected != nil {
		for i, s := range m.servers {
			if s.ID == m.connected.ServerID {
				m.idx = i
				break
			}
		}
	}
	return m, nil
}

// --- input ---------------------------------------------------------------

func readKeys() []tuiKey {
	var buf [512]byte
	n, err := os.Stdin.Read(buf[:])
	if err != nil || n <= 0 {
		return nil
	}
	return parseKeys(buf[:n])
}

// parseKeys decodes a chunk of terminal bytes into logical keys. Arrow
// keys arrive as ESC [ A / ESC [ B (virtual-terminal input).
func parseKeys(b []byte) []tuiKey {
	var keys []tuiKey
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case 0x1b:
			if i+2 < len(b) && b[i+1] == '[' {
				switch b[i+2] {
				case 'A':
					keys = append(keys, keyUp)
				case 'B':
					keys = append(keys, keyDown)
				default:
					keys = append(keys, keyIgnore)
				}
				i += 2
			} else {
				keys = append(keys, keyQuit)
			}
		case '\r', '\n':
			if b[i] == '\r' && i+1 < len(b) && b[i+1] == '\n' {
				i++
			}
			keys = append(keys, keyEnter)
		case 'i', 'I':
			keys = append(keys, keyInstall)
		case 'p', 'P':
			keys = append(keys, keyPing)
		case 'r', 'R':
			keys = append(keys, keyRefresh)
		case 'q', 'Q', 0x03:
			keys = append(keys, keyQuit)
		default:
			keys = append(keys, keyIgnore)
		}
	}
	return keys
}

// --- actions ---------------------------------------------------------------

func (m *tuiModel) toggleConnect() {
	m.refreshStatus()
	if m.connected != nil && (len(m.servers) == 0 || m.servers[m.idx].ID == m.connected.ServerID) {
		m.busy = "Отключение…"
		m.render()
		err := bridge.Stop(m.connected)
		m.busy = ""
		m.refreshStatus()
		if err != nil {
			m.msg = err.Error()
		}
		return
	}
	if m.gui || len(m.servers) == 0 {
		return
	}
	srv := m.servers[m.idx]
	m.busy = "Подключение · " + srv.Name
	m.render()
	_, err := connect(bridge.SpawnOpts{TUN: m.tun, ServerID: srv.ID, ProfileKey: bridge.ProfileKey(srv.ID, srv.FullConfig), TestURL: m.testURL, LogLevel: "warning"})
	m.busy = ""
	m.refreshStatus()
	if err != nil {
		m.msg = err.Error()
		return
	}
	m.msg = ""
}

// Probe sequentially on one worker. Only the event loop mutates the UI.
func (m *tuiModel) pingAll() {
	m.msg = ""
	m.probing = 1
	m.results = make(chan pingResult)
	go func(servers []incydb.Server, testURL string, ch chan pingResult) {
		defer close(ch)
		lib, err := bridge.LocateCore("")
		if err != nil {
			ch <- pingResult{err: err}
			return
		}
		core, err := bridge.Open(lib)
		if err != nil {
			ch <- pingResult{err: err}
			return
		}
		defer core.Close()
		if geo := paths.Detect().GeoDir(); geo != "" {
			_ = core.SetAssetsPath(geo)
		}
		for i, s := range servers {
			ms, err := core.PingConfig(bridge.StripInbounds(s.FullConfig), 5, testURL)
			if err != nil || ms <= 0 || ms >= 10000 {
				ms = -1
			}
			ch <- pingResult{index: i, ms: ms}
		}
	}(m.servers, m.testURL, m.results)
}

func (m *tuiModel) loadRouting() {
	rp, err := bridge.LoadRouting(paths.Detect())
	m.routing = ""
	if err != nil {
		m.routing = "ошибка профиля INCY"
	} else if rp != nil {
		m.routing = rp.Name
	}
}

func (m *tuiModel) reload() {
	db, err := openDB()
	if err != nil {
		m.msg = "reload: " + err.Error()
		return
	}
	servers, err := db.Servers()
	db.Close()
	if err != nil {
		m.msg = "reload: " + err.Error()
		return
	}
	m.loadRouting()
	m.servers = servers
	m.lat = make([]int64, len(servers))

	if m.idx >= len(m.servers) {
		m.idx = len(m.servers) - 1
	}
	if m.idx < 0 {
		m.idx = 0
	}
	m.msg = "Список обновлён"
}

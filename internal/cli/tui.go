package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
	"incy-cli/internal/prefs"
)

// tuiKey is one logical key press.
type tuiKey int

const (
	keyIgnore tuiKey = iota
	keyQuit
	keyUp
	keyDown
	keyEnter
	keyPing
	keyRefresh
	keyInstall
	keySearch
	keyFavorite
	keyOnlyFavorites
	keySort
	keyRouting
	keyEsc
	keyBackspace
	keyText // a printable rune, stored in tuiEvent.r
)

// tuiEvent is one decoded key press: a named key or a typed rune.
type tuiEvent struct {
	key tuiKey
	r   rune
}

// tuiModel is the interactive server picker's state.
type tuiModel struct {
	servers                      []incydb.Server
	view                         []int   // indexes into servers: filtered and sorted
	idx                          int     // cursor into view
	lastID                       string  // last selected server, survives an empty filter
	scroll                       int     // first visible row
	lat                          []int64 // indexed by servers: 0: from database, -1: failed probe
	fav                          map[string]bool
	favPath                      string
	query                        string
	search                       bool // typing into the search field
	onlyFav                      bool
	sortPing                     bool
	connected                    *bridge.Status
	dirs                         paths.Paths // app directories; overridable in tests
	routing, msg, busy, testURL  string
	routingOn                    bool   // a downloaded routing profile is selected
	routingErr                   bool   // selected profile is missing or unsupported
	routingID                    string // ID of that profile
	pickRouting                  bool   // routing profile picker is open
	routingList                  []routingEntry
	routingPick, routingScroll   int
	subs                         []incydb.Subscription
	speedIn, speedOut            float64 // bytes per second through the TUN adapter
	speedOK                      bool
	speedPrevIn, speedPrevOut    uint64
	speedAt                      time.Time
	prevBytes                    bool
	bytesOf                      func(string) (uint64, uint64, bool) // test override
	now                          func() time.Time                    // test clock
	tun, gui, missingRoutes      bool
	serviceReady, confirmInstall bool
	probing                      int // one-based index into servers, zero when idle
	results                      chan pingResult
}

// routingEntry is one choice in the routing profile picker. An empty ID
// means "server rules": routing profiles are disabled in Desktop.
type routingEntry struct {
	ID, Name string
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

	keys := make(chan []tuiEvent)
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
			live := m.sampleSpeed()
			if !changed && !live && w == nw && h == nh {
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
			if m.sortPing {
				m.rebuildView()
			}
			m.probing = result.index + 2
			if m.probing > len(m.servers) {
				m.probing = 0
			}
		case batch, open := <-keys:
			if !open {
				return 0, nil
			}
			for _, ev := range batch {
				if m.handleKey(ev) {
					return 0, nil
				}
			}
		}
		m.render()
	}
}

// handleKey applies one key press to the model. It returns true when the
// TUI should close (q, Esc in the list, Ctrl+C).
func (m *tuiModel) handleKey(ev tuiEvent) bool {
	if ev.key == keyQuit {
		return true
	}
	if m.confirmInstall {
		m.confirmInstall = false
		if ev.key == keyEnter {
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
		return false
	}
	if m.pickRouting {
		switch ev.key {
		case keyUp:
			m.moveRouting(-1)
		case keyDown:
			m.moveRouting(1)
		case keyEnter:
			if m.routingPick >= 0 && m.routingPick < len(m.routingList) {
				entry := m.routingList[m.routingPick]
				m.pickRouting = false
				m.applyRouting(entry)
			}
		case keyEsc:
			m.pickRouting = false
			m.msg = ""
		}
		return false
	}
	if m.search {
		switch ev.key {
		case keyText:
			m.query += string(ev.r)
			m.rebuildView()
		case keyBackspace:
			if r := []rune(m.query); len(r) > 0 {
				m.query = string(r[:len(r)-1])
			}
			m.rebuildView()
		case keyEnter:
			m.search = false
			if m.query != "" {
				m.msg = fmt.Sprintf("Фильтр «%s» · найдено %d из %d", clip(m.query, 24), len(m.view), len(m.servers))
			}
		case keyEsc:
			m.search = false
			m.query = ""
			m.rebuildView()
		case keyUp:
			m.move(-1)
		case keyDown:
			m.move(1)
		}
		return false
	}
	switch ev.key {
	case keyEsc:
		return true
	case keyUp:
		m.move(-1)
	case keyDown:
		m.move(1)
	case keyEnter:
		m.toggleConnect()
	case keyText:
		switch normalKey(ev.r) {
		case keyQuit:
			return true
		case keyPing:
			if m.results == nil && len(m.servers) > 0 {
				m.pingAll()
			}
		case keyRefresh:
			if m.results == nil {
				m.reload()
				m.refreshStatus()
			}
		case keyInstall:
			if m.canManageService() {
				m.confirmInstall = true
			}
		case keySearch:
			m.search = true
		case keyFavorite:
			m.toggleFavorite()
		case keyOnlyFavorites:
			m.onlyFav = !m.onlyFav
			m.rebuildView()
			if m.onlyFav {
				m.msg = "Только избранные · v показывает все"
			} else {
				m.msg = ""
			}
		case keySort:
			m.sortPing = !m.sortPing
			m.rebuildView()
			if m.sortPing {
				m.msg = "Сортировка: по пингу"
			} else {
				m.msg = "Сортировка: порядок базы"
			}
		case keyRouting:
			m.openRoutingPicker()
		}
	}
	return false
}

// normalKey maps a typed rune to a command. Latin letters and the matching
// Russian layout keys are accepted, so hotkeys work without switching layout.
func normalKey(r rune) tuiKey {
	switch r {
	case 'q', 'Q', 'й', 'Й':
		return keyQuit
	case 'p', 'P', 'з', 'З':
		return keyPing
	case 'r', 'R', 'к', 'К':
		return keyRefresh
	case 'i', 'I', 'ш', 'Ш':
		return keyInstall
	case '/':
		return keySearch
	case 'f', 'F', 'а', 'А':
		return keyFavorite
	case 'v', 'V', 'м', 'М':
		return keyOnlyFavorites
	case 's', 'S', 'ы', 'Ы':
		return keySort
	case 't', 'T', 'е', 'Е':
		return keyRouting
	}
	return keyIgnore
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
	if m.connected != nil {
		m.pickRouting = false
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
	subs, subErr := db.Subscriptions()
	db.Close()
	if err != nil {
		return nil, err
	}
	if subErr != nil {
		subs = nil
	}
	m := &tuiModel{
		servers: servers,
		subs:    subs,
		lat:     make([]int64, len(servers)),
		testURL: "https://www.gstatic.com/generate_204",
		favPath: tuiStorePath(),
		dirs:    paths.Detect(),
	}
	m.fav = loadFavorites(m.favPath)
	selectedID := ""
	if p, err := loadPrefs(); err == nil {
		if u := p.View().PingTestURL; u != "" {
			m.testURL = u
		}
		selectedID = p.View().SelectedServerID
	}
	m.loadRouting()
	m.connected = bridge.ReadStatus()
	m.rebuildView()
	// Cursor follows the active connection first, then the app's selection.
	if m.connected == nil || !m.selectByID(m.connected.ServerID) {
		m.selectByID(selectedID)
	}
	m.rememberSelection()
	return m, nil
}

// --- input ---------------------------------------------------------------

func readKeys() []tuiEvent {
	var buf [512]byte
	n, err := os.Stdin.Read(buf[:])
	if err != nil || n <= 0 {
		return nil
	}
	return parseKeys(buf[:n])
}

// parseKeys decodes a chunk of terminal bytes into events. VT sequences
// (arrows ESC [ A / ESC [ B, cursor-mode ESC O A) become named keys; any
// other printable rune becomes keyText so the search field can see it and
// the model decides whether it is a command or typed text.
func parseKeys(b []byte) []tuiEvent {
	var evs []tuiEvent
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == 0x1b:
			if i+1 < len(b) && (b[i+1] == '[' || b[i+1] == 'O') {
				j := i + 2
				for j < len(b) && b[j] >= 0x20 && b[j] <= 0x3f {
					j++
				}
				if j < len(b) {
					switch b[j] {
					case 'A':
						evs = append(evs, tuiEvent{key: keyUp})
					case 'B':
						evs = append(evs, tuiEvent{key: keyDown})
					default:
						evs = append(evs, tuiEvent{key: keyIgnore})
					}
					i = j + 1
					continue
				}
			}
			evs = append(evs, tuiEvent{key: keyEsc})
			i++
		case c == '\r' || c == '\n':
			if c == '\r' && i+1 < len(b) && b[i+1] == '\n' {
				i++
			}
			evs = append(evs, tuiEvent{key: keyEnter})
			i++
		case c == 0x03:
			evs = append(evs, tuiEvent{key: keyQuit})
			i++
		case c == 0x7f || c == 0x08:
			evs = append(evs, tuiEvent{key: keyBackspace})
			i++
		default:
			r, size := utf8.DecodeRune(b[i:])
			i += size
			if r == utf8.RuneError && size == 1 {
				continue
			}
			if unicode.IsPrint(r) {
				evs = append(evs, tuiEvent{key: keyText, r: r})
			}
		}
	}
	return evs
}

// --- view ------------------------------------------------------------------

func (m *tuiModel) rows() int {
	if m.view == nil {
		return len(m.servers)
	}
	return len(m.view)
}

// rowServer maps a visible row to its index in m.servers. A nil view is
// the unfiltered identity list (used by tests and before the first rebuild).
func (m *tuiModel) rowServer(row int) (int, bool) {
	if m.view == nil {
		if row < 0 || row >= len(m.servers) {
			return 0, false
		}
		return row, true
	}
	if row < 0 || row >= len(m.view) {
		return 0, false
	}
	return m.view[row], true
}

func (m *tuiModel) selected() (int, bool) {
	if m.idx < 0 || m.idx >= m.rows() {
		return 0, false
	}
	return m.rowServer(m.idx)
}

func (m *tuiModel) move(d int) {
	n := m.rows()
	if n == 0 {
		return
	}
	m.idx = min(max(m.idx+d, 0), n-1)
}

func (m *tuiModel) filtered() bool {
	return m.query != "" || m.onlyFav
}

func (m *tuiModel) selectByID(id string) bool {
	if id == "" {
		return false
	}
	for row, fi := range m.view {
		if m.servers[fi].ID == id {
			m.idx = row
			return true
		}
	}
	return false
}

// rememberSelection stores the server under the cursor so that the cursor
// can return to it when an empty filter is cleared.
func (m *tuiModel) rememberSelection() {
	if fi, ok := m.selected(); ok {
		m.lastID = m.servers[fi].ID
	}
}

// rebuildView recomputes the visible rows (favorites filter, search query,
// ping order) and keeps the cursor on the same server when it is still
// shown, so live ping results never move the selection.
func (m *tuiModel) rebuildView() {
	keep := m.lastID
	if fi, ok := m.selected(); ok {
		keep = m.servers[fi].ID
	}
	tokens := strings.Fields(strings.ToLower(m.query))
	view := make([]int, 0, len(m.servers))
	for i, s := range m.servers {
		if m.onlyFav && !m.fav[s.ID] {
			continue
		}
		if len(tokens) > 0 && !serverMatches(s, tokens) {
			continue
		}
		view = append(view, i)
	}
	if m.sortPing {
		sort.SliceStable(view, func(a, b int) bool {
			la, lb := m.effectiveLatency(view[a]), m.effectiveLatency(view[b])
			ka, kb := la > 0 && la < 10000, lb > 0 && lb < 10000
			if ka != kb {
				return ka
			}
			if !ka {
				return false
			}
			return la < lb
		})
	}
	m.view = view
	if keep != "" {
		for i, fi := range view {
			if m.servers[fi].ID == keep {
				m.idx = i
				m.rememberSelection()
				return
			}
		}
	}
	m.idx = min(max(m.idx, 0), max(0, len(view)-1))
	m.rememberSelection()
}

// serverMatches reports whether every search token occurs in the server's
// name, address, protocol or id (case-insensitive).
func serverMatches(s incydb.Server, tokens []string) bool {
	hay := strings.ToLower(s.Name + " " + s.Address + " " + s.Protocol + " " + s.ID)
	for _, t := range tokens {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

// effectiveLatency returns the latency shown for a server: a probe result
// when there is one, otherwise the value saved by the app in the database.
func (m *tuiModel) effectiveLatency(i int) int64 {
	ms := m.lat[i]
	if ms == 0 {
		ms = int64(m.servers[i].Latency)
	}
	return ms
}

func (m *tuiModel) toggleFavorite() {
	fi, ok := m.selected()
	if !ok {
		return
	}
	s := m.servers[fi]
	if m.fav == nil {
		m.fav = map[string]bool{}
	}
	if m.fav[s.ID] {
		delete(m.fav, s.ID)
		m.msg = "Убрано из избранного · " + s.Name
	} else {
		m.fav[s.ID] = true
		m.msg = "В избранном · " + s.Name
	}
	if err := saveFavorites(m.favPath, m.fav); err != nil {
		m.msg = "Избранное: " + err.Error()
	}
	m.rebuildView()
}

// --- actions ---------------------------------------------------------------

func (m *tuiModel) toggleConnect() {
	m.refreshStatus()
	cur, has := m.selected()
	if m.connected != nil && (!has || m.servers[cur].ID == m.connected.ServerID) {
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
	if m.gui || !has {
		return
	}
	srv := m.servers[cur]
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

// appPaths returns the directories the model reads; zero paths fall back to
// the real ones so tests that only exercise rendering need no setup.
func (m *tuiModel) appPaths() paths.Paths {
	if m.dirs == (paths.Paths{}) {
		return paths.Detect()
	}
	return m.dirs
}

func (m *tuiModel) loadRouting() {
	rp, err := bridge.LoadRouting(m.appPaths())
	m.routing = ""
	m.routingOn, m.routingErr, m.routingID = false, false, ""
	if err != nil {
		m.routing, m.routingErr = "ошибка профиля INCY", true
	} else if rp != nil {
		// Built-in profiles and disabled profiles leave rp nil.
		m.routing, m.routingOn, m.routingID = rp.Name, true, rp.ID
	}
}

// routingActive reports whether the picker row is the current selection.
func (m *tuiModel) routingActive(id string) bool {
	if m.routingErr {
		return false
	}
	if id == "" {
		return !m.routingOn
	}
	return m.routingOn && m.routingID == id
}

func (m *tuiModel) openRoutingPicker() {
	if m.connected != nil {
		m.msg = "Отключи CLI, чтобы сменить профиль маршрутизации"
		return
	}
	m.loadRouting()
	if m.routingErr {
		m.msg = "Профиль INCY: выбери другой или обнови профиль в Desktop"
	}
	entries := []routingEntry{{Name: "Правила сервера (профили выключены)"}}
	for _, p := range bridge.ListRoutingProfiles(m.appPaths()) {
		entries = append(entries, routingEntry{ID: p.ID, Name: p.Name})
	}
	m.routingList = entries
	m.routingPick, m.routingScroll = 0, 0
	for i, e := range entries {
		if m.routingActive(e.ID) {
			m.routingPick = i
			break
		}
	}
	m.pickRouting = true
}

func (m *tuiModel) moveRouting(d int) {
	n := len(m.routingList)
	if n == 0 {
		return
	}
	m.routingPick = min(max(m.routingPick+d, 0), n-1)
}

// applyRouting writes the selection into Desktop's preferences.json, the
// same place the app keeps it, preserving every other key. The profile file
// is re-validated first so the app is never pointed at a broken profile.
func (m *tuiModel) applyRouting(e routingEntry) {
	p := m.appPaths()
	pr, err := prefs.Load(p.PrefsPath())
	if err != nil {
		m.msg = "Профиль: " + err.Error()
		return
	}
	if e.ID == "" {
		err = pr.SetRaw("routingProfilesEnabled", []byte("false"))
	} else {
		if _, verr := bridge.LoadRoutingProfile(p, e.ID); verr != nil {
			m.msg = "Профиль: " + verr.Error()
			return
		}
		if err = pr.SetString("selectedProfileId", e.ID); err == nil {
			err = pr.SetRaw("routingProfilesEnabled", []byte("true"))
		}
	}
	if err != nil {
		m.msg = "Профиль: " + err.Error()
		return
	}
	m.loadRouting()
	name := e.Name
	if e.ID == "" {
		name = "правила сервера"
	}
	m.msg = "Профиль INCY: " + name
	if m.gui {
		m.msg += " · GUI может перезаписать выбор"
	}
	if m.serviceReady {
		m.msg += " · i → Enter обновит службу"
	}
}

func (m *tuiModel) reload() {
	db, err := openDB()
	if err != nil {
		m.msg = "reload: " + err.Error()
		return
	}
	servers, err := db.Servers()
	subs, subErr := db.Subscriptions()
	db.Close()
	if err != nil {
		m.msg = "reload: " + err.Error()
		return
	}
	if subErr != nil {
		subs = nil
	}
	m.loadRouting()
	m.servers = servers
	m.subs = subs
	m.lat = make([]int64, len(servers))
	m.rebuildView()
	m.msg = "Список обновлён"
}

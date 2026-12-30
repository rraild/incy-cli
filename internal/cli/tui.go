package cli

import (
	"flag"
	"fmt"
	"time"

	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
)

// tuiModel is the interactive server picker's state.
type tuiModel struct {
	language
	servers  []incydb.Server
	subs     []incydb.Subscription
	view     []int   // indexes into servers: filtered and sorted
	idx      int     // cursor into view
	lastID   string  // last selected server, survives an empty filter
	scroll   int     // first visible row
	lat      []int64 // indexed by servers: 0: from database, -1: failed probe
	fav      map[string]bool
	favPath  string
	query    string
	search   bool // typing into the search field
	onlyFav  bool
	sortPing bool

	connected                    *bridge.Status
	dirs                         paths.Paths // app directories; overridable in tests
	msg, busy, testURL           string
	tun, gui, missingRoutes      bool
	serviceReady, confirmInstall bool
	probing                      int // one-based index into servers, zero when idle
	results                      chan pingResult

	routing                    string
	routingOn                  bool   // a downloaded routing profile is selected
	routingErr                 bool   // selected profile is missing or unsupported
	routingID                  string // ID of that profile
	pickRouting                bool   // routing profile picker is open
	routingList                []routingEntry
	routingPick, routingScroll int
	apps                       *appPicker

	speedIn, speedOut         float64 // bytes per second through the TUN adapter
	rxHistory, txHistory      rateSeries
	speedOK                   bool
	speedPrevIn, speedPrevOut uint64
	speedAt                   time.Time
	prevBytes                 bool
	bytesOf                   func(string) (uint64, uint64, bool) // test override
	now                       func() time.Time                    // test clock
}

// cmdTUI runs the interactive server picker: arrows to move, Enter to
// connect/disconnect, p to ping everything, q to quit.
func cmdTUI(args []string) (int, error) {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	proxy := fs.Bool("proxy", false, "local SOCKS5 + HTTP only")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if !*proxy && mobileDefault() && bridge.ReadStatus() == nil {
		return cmdMobile([]string{"tui"})
	}
	if socket := defaultGateway(); !*proxy && socket != "" && bridge.ReadStatus() == nil {
		return gatewayTUI(socket)
	}
	session, err := beginSession()
	if err != nil {
		return 1, err
	}
	defer session.Close()
	m, err := newTUI()
	if err != nil {
		return 1, err
	}
	m.tun = bridge.DefaultTUN && !*proxy

	restore, err := rawMode()
	if err != nil {
		return 1, err
	}
	defer startAutoUpdate()()
	defer restore()
	fmt.Print("\x1b[?1049h\x1b[?25l\x1b[2J")
	defer fmt.Print("\x1b[0m\x1b[?25h\x1b[?1049l")

	return m.run(sessionKeys(session, keyEvents()))
}

func (m *tuiModel) run(keys <-chan []tuiEvent) (int, error) {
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

func newTUI() (*tuiModel, error) {
	m := &tuiModel{
		testURL: "https://www.gstatic.com/generate_204",
		favPath: tuiStorePath(),
		dirs:    paths.Detect(),
	}
	m.fav = loadFavorites(m.favPath)
	m.language = loadLanguage(m.favPath)
	if err := m.loadServers(); err != nil {
		return nil, err
	}
	selectedID := ""
	if p, err := loadPrefs(); err == nil {
		if u := p.View().PingTestURL; u != "" {
			m.testURL = u
		}
		selectedID = p.View().SelectedServerID
	}
	m.connected = bridge.ReadStatus()
	// Cursor follows the active connection first, then the app's selection.
	if m.connected == nil || !m.selectByID(m.connected.ServerID) {
		m.selectByID(selectedID)
	}
	m.rememberSelection()
	return m, nil
}

func (m *tuiModel) loadServers() error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	servers, err := db.Servers()
	if err != nil {
		return err
	}
	// Quotas are optional in older Desktop databases.
	subs, subErr := db.Subscriptions()
	if subErr != nil {
		subs = nil
	}
	m.loadRouting()
	m.subs = subs
	m.replaceServers(servers)
	return nil
}

func (m *tuiModel) reload() {
	if err := m.loadServers(); err != nil {
		m.msg = "reload: " + err.Error()
		return
	}
	m.msg = m.tr("Список обновлён", "List refreshed")
}

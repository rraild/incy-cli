package cli

import (
	"io"

	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
)

type pingResult struct {
	index int
	ms    int64
	err   error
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

func (m *tuiModel) toggleConnect() {
	m.refreshStatus()
	cur, has := m.selected()
	if m.connected != nil && (!has || m.servers[cur].ID == m.connected.ServerID) {
		m.busy = m.tr("Отключение…", "Disconnecting…")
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
	m.busy = m.tr("Подключение · ", "Connecting · ") + displayServerName(srv.Name)
	m.render()
	_, err := connect(bridge.SpawnOpts{TUN: m.tun, ServerID: srv.ID, ProfileKey: bridge.ProfileKey(srv.ID, srv.FullConfig), TestURL: m.testURL, LogLevel: "warning"})
	m.busy = ""
	m.refreshStatus()
	if err != nil {
		m.msg = m.appError(err).Error()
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

func (m *tuiModel) manageService() {
	action := "install"
	m.busy = m.tr("Установка службы…", "Installing service…")
	if m.serviceReady {
		action = "refresh"
		m.busy = m.tr("Обновление профилей…", "Refreshing profiles…")
	}
	m.render()
	err := bridge.ServiceCommand(action, io.Discard)
	m.busy = ""
	m.refreshStatus()
	if err != nil {
		m.msg = err.Error()
	} else {
		m.loadRouting()
		m.msg = m.tr("Служба готова · выбери сервер и нажми Enter", "Service ready · select a server and press Enter")
	}
}

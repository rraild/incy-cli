package cli

import (
	"incy-cli/internal/bridge"
	"incy-cli/internal/paths"
	"incy-cli/internal/prefs"
)

// routingEntry is one choice in the routing profile picker. An empty ID
// means "server rules": routing profiles are disabled in Desktop.
type routingEntry struct {
	ID, Name string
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
	} else if rp.HasProfile() {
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
		m.msg = m.tr("Отключи CLI, чтобы сменить профиль маршрутизации", "Disconnect to change the routing profile")
		return
	}
	m.loadRouting()
	m.msg = ""
	if m.routingErr {
		m.msg = m.tr("Профиль INCY: выбери другой или обнови профиль в Desktop", "Choose another INCY profile or refresh it in Desktop")
	}
	entries := []routingEntry{{Name: m.tr("Правила сервера (профили выключены)", "Server rules (profiles disabled)")}}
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
		m.msg = m.tr("Профиль: ", "Profile: ") + err.Error()
		return
	}
	if e.ID == "" {
		err = pr.SetRaw("routingProfilesEnabled", []byte("false"))
	} else {
		if _, verr := bridge.LoadRoutingProfile(p, e.ID); verr != nil {
			m.msg = m.tr("Профиль: ", "Profile: ") + verr.Error()
			return
		}
		if err = pr.SetString("selectedProfileId", e.ID); err == nil {
			err = pr.SetRaw("routingProfilesEnabled", []byte("true"))
		}
	}
	if err != nil {
		m.msg = m.tr("Профиль: ", "Profile: ") + err.Error()
		return
	}
	m.loadRouting()
	name := e.Name
	if e.ID == "" {
		name = m.tr("правила сервера", "server rules")
	}
	m.msg = m.tr("Профиль INCY: ", "INCY profile: ") + name
	if m.gui {
		m.msg += m.tr(" · GUI может перезаписать выбор", " · Desktop may overwrite changes")
	}
	if m.serviceReady {
		m.msg += m.tr(" · i → Enter обновит службу", " · i → Enter to refresh the service")
	}
}

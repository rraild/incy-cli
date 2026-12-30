package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"incy-cli/internal/bridge"
	"incy-cli/internal/paths"
	"incy-cli/internal/prefs"
)

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readView(t *testing.T, p paths.Paths) (prefs.View, *prefs.Prefs) {
	t.Helper()
	pr, err := prefs.Load(p.PrefsPath())
	if err != nil {
		t.Fatal(err)
	}
	return pr.View(), pr
}

func TestRoutingPicker(t *testing.T) {
	dir := t.TempDir()
	p := paths.Paths{PrefsDir: dir}
	writeFile(t, p.PrefsPath(), `{"appTheme":"midnight","routingProfilesEnabled":true,"selectedProfileId":"evpn-a","selectedServerId":"pl-2"}`)
	routing := filepath.Join(dir, "routing")
	writeFile(t, filepath.Join(routing, "evpn-a.json"), `{"id":"evpn-a","name":"Альфа VPN","globalProxy":true,"routeOrder":"block-proxy-direct"}`)
	writeFile(t, filepath.Join(routing, "evpn-b.json"), `{"id":"evpn-b","name":"Бета VPN","globalProxy":true,"directSites":["domain:example.test"]}`)
	writeFile(t, filepath.Join(routing, "evpn-fake.json"), `{"id":"evpn-fake","name":"Fake","globalProxy":true,"fakeDNS":true}`)

	m := testTUI()
	m.dirs = p
	m.loadRouting()
	if !m.routingOn || m.routingID != "evpn-a" || m.routing != "Альфа VPN" {
		t.Fatalf("initial routing: on=%v id=%q name=%q", m.routingOn, m.routingID, m.routing)
	}
	if normalKey('t') != keyRouting || normalKey('е') != keyRouting {
		t.Fatal("routing hotkey")
	}
	m.handleKey(tuiEvent{key: keyText, r: 't'})
	if !m.pickRouting {
		t.Fatal("picker did not open")
	}
	if len(m.routingList) != 3 || m.routingList[0].ID != "" || m.routingList[1].ID != "evpn-a" || m.routingList[2].ID != "evpn-b" {
		t.Fatalf("picker entries: %#v", m.routingList)
	}
	if m.routingPick != 1 {
		t.Fatalf("cursor should start on the current profile: %d", m.routingPick)
	}
	f := m.frame(100, 20)
	for _, want := range []string{"Профиль маршрутизации INCY", "Альфа VPN", "Бета VPN", "✓", "Enter выбрать"} {
		if !strings.Contains(f, want) {
			t.Fatalf("picker frame missing %q", want)
		}
	}
	// Move to Beta, select it; service refresh and GUI overwrite are flagged.
	m.handleKey(tuiEvent{key: keyDown})
	m.serviceReady = true
	m.gui = true
	m.handleKey(tuiEvent{key: keyEnter})
	if m.pickRouting {
		t.Fatal("picker should close after Enter")
	}
	v, pr := readView(t, p)
	if !v.RoutingProfilesEnabled || v.SelectedProfileID != "evpn-b" {
		t.Fatalf("prefs not updated: %+v", v)
	}
	if raw, ok := pr.Get("appTheme"); !ok || string(raw) != `"midnight"` {
		t.Fatalf("unknown preference lost: %s", raw)
	}
	if m.routing != "Бета VPN" || !strings.Contains(m.msg, "Бета VPN") || !strings.Contains(m.msg, "обновит службу") || !strings.Contains(m.msg, "GUI может перезаписать") {
		t.Fatalf("after select: routing=%q msg=%q", m.routing, m.msg)
	}
	// Reopen: cursor on Beta; move to "server rules" and apply.
	m.serviceReady, m.gui = false, false
	m.handleKey(tuiEvent{key: keyText, r: 't'})
	if m.routingPick != 2 {
		t.Fatalf("cursor should be on Beta: %d", m.routingPick)
	}
	m.handleKey(tuiEvent{key: keyUp})
	m.handleKey(tuiEvent{key: keyUp})
	m.handleKey(tuiEvent{key: keyEnter})
	v, _ = readView(t, p)
	if v.RoutingProfilesEnabled || v.SelectedProfileID != "evpn-b" {
		t.Fatalf("disable prefs: %+v", v)
	}
	if m.routingOn || m.routing != "" || !strings.Contains(m.msg, "правила сервера") {
		t.Fatalf("after disable: on=%v name=%q msg=%q", m.routingOn, m.routing, m.msg)
	}
	// Esc cancels without touching prefs.
	m.handleKey(tuiEvent{key: keyText, r: 't'})
	if m.routingPick != 0 {
		t.Fatalf("cursor should be on server rules: %d", m.routingPick)
	}
	m.handleKey(tuiEvent{key: keyDown})
	m.handleKey(tuiEvent{key: keyEsc})
	if m.pickRouting || m.msg != "" {
		t.Fatalf("esc: pick=%v msg=%q", m.pickRouting, m.msg)
	}
	v, _ = readView(t, p)
	if v.RoutingProfilesEnabled || v.SelectedProfileID != "evpn-b" {
		t.Fatalf("esc changed prefs: %+v", v)
	}
	// A connected CLI blocks the picker.
	m.connected = &bridge.Status{ServerID: "pl-1"}
	m.handleKey(tuiEvent{key: keyText, r: 't'})
	if m.pickRouting || !strings.Contains(m.msg, "Отключи CLI") {
		t.Fatalf("connected should block picker: pick=%v msg=%q", m.pickRouting, m.msg)
	}
	// Broken selected profile: picker still opens so the user can fix it.
	m.connected = nil
	writeFile(t, p.PrefsPath(), `{"routingProfilesEnabled":true,"selectedProfileId":"evpn-missing"}`)
	m.loadRouting()
	if m.routing != "ошибка профиля INCY" || m.routingOn {
		t.Fatalf("broken profile: name=%q on=%v", m.routing, m.routingOn)
	}
	m.handleKey(tuiEvent{key: keyText, r: 't'})
	if !m.pickRouting || m.msg == "" {
		t.Fatalf("picker should open on broken selection: pick=%v msg=%q", m.pickRouting, m.msg)
	}
	m.handleKey(tuiEvent{key: keyDown})
	m.handleKey(tuiEvent{key: keyEnter})
	if m.routing != "Альфа VPN" {
		t.Fatalf("recovery failed: %q", m.routing)
	}
}

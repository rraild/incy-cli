package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/rivo/uniseg"
	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
	"incy-cli/internal/prefs"
)

func TestFrames(t *testing.T) {
	m := tuiModel{servers: make([]incydb.Server, 43), lat: make([]int64, 43), idx: 42, tun: true}
	m.servers[42].Name = "🇵🇱 Варшава 🇯🇵 東京\r\n\x1b[2J"
	row := regexp.MustCompile("\\x1b\\[[0-9]+;1H")
	vt := regexp.MustCompile("\\x1b\\[[0-9;]*[mKJ]")
	for _, width := range []int{10, 25, 40, 58, 79, 80, 100, 132} {
		for _, h := range []int{3, 6, 12, 25, 60} {
			frame := m.frame(width, h)
			if strings.ContainsAny(frame, "\r\n") || strings.Contains(frame, "\x1b[2J") {
				t.Fatal("line wrap or escape injection")
			}
			lines := row.Split(frame, -1)[1:]
			if len(lines) > h {
				t.Fatal("scrolled past bottom")
			}
			for _, line := range lines {
				if n := uniseg.StringWidth(vt.ReplaceAllString(line, "")); n >= width {
					t.Fatalf("width=%d got %d", width, n)
				}
			}
			if width >= 25 && h >= 6 && (strings.Count(frame, "Enter") != 1 || !strings.Contains(frame, "43/43") || !strings.Contains(frame, selected)) {
				t.Fatal("missing cursor or repeated footer")
			}
		}
	}
}

func TestKeys(t *testing.T) {
	got := parseKeys([]byte("\x1b[B\x1b[A\r\npRq"))
	want := []tuiEvent{
		{key: keyDown}, {key: keyUp}, {key: keyEnter},
		{key: keyText, r: 'p'}, {key: keyText, r: 'R'}, {key: keyText, r: 'q'},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("key decoding: %#v", got)
	}
	// Esc alone, both backspace codes and a Cyrillic UTF-8 rune.
	got = parseKeys([]byte{0x1b, 0x7f, 0x08, 0xd0, 0xbf})
	want = []tuiEvent{{key: keyEsc}, {key: keyBackspace}, {key: keyBackspace}, {key: keyText, r: 'п'}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("edit keys: %#v", got)
	}
	// Ctrl+C always quits, even while typing.
	if got := parseKeys([]byte{0x03}); !reflect.DeepEqual(got, []tuiEvent{{key: keyQuit}}) {
		t.Fatalf("ctrl+c: %#v", got)
	}
	// Cursor-mode arrows (ESC O A/B) and longer CSI sequences.
	if got := parseKeys([]byte("\x1bOA\x1bOB\x1b[3~")); !reflect.DeepEqual(got, []tuiEvent{{key: keyUp}, {key: keyDown}, {key: keyIgnore}}) {
		t.Fatalf("ss3 arrows: %#v", got)
	}
}

func TestInstallAction(t *testing.T) {
	m := tuiModel{servers: make([]incydb.Server, 1), lat: []int64{0}, tun: true}
	if !strings.Contains(m.frame(90, 12), "i служба") || normalKey('i') != keyInstall || normalKey('I') != keyInstall || normalKey('ш') != keyInstall {
		t.Fatal("missing install action")
	}
	m.confirmInstall = true
	if !strings.Contains(m.frame(90, 12), "Esc отмена") {
		t.Fatal("missing confirmation")
	}
	m.confirmInstall = false
	m.serviceReady = true
	if m.canInstall() || strings.Contains(m.frame(90, 12), "i служба") {
		t.Fatal("service already installed")
	}
	m.serviceReady = false
	m.tun = false
	if m.canInstall() {
		t.Fatal("proxy mode should not offer service installation")
	}
}

func TestLayouts(t *testing.T) {
	m := testTUI()
	m.fav = map[string]bool{"pl-1": true}
	m.onlyFav = true
	m.query = "👨‍👩‍👧‍👦 семейный очень длинный запрос"
	m.idx = 1
	m.msg = "ошибка"
	m.routingList = []routingEntry{
		{Name: "Правила сервера (профили выключены)"},
		{ID: "evpn-1", Name: "👨‍👩‍👧‍👦 Очень длинное имя профиля маршрутизации EVPN"},
		{ID: "evpn-2", Name: "Рабочий профиль"},
	}
	vt := regexp.MustCompile("\\x1b\\[[0-9;]*[mKJ]")
	row := regexp.MustCompile("\\x1b\\[[0-9]+;1H")
	for _, width := range []int{25, 40, 58, 79, 100} {
		for _, mode := range []int{0, 1, 2, 3} {
			m.search = mode == 1
			m.confirmInstall = mode == 2
			m.pickRouting = mode == 3
			m.routingPick = 1
			frame := m.frame(width, 14)
			if strings.ContainsAny(frame, "\r\n") {
				t.Fatal("line wrap")
			}
			for _, line := range row.Split(frame, -1)[1:] {
				if n := uniseg.StringWidth(vt.ReplaceAllString(line, "")); n >= width {
					t.Fatalf("width=%d mode=%d got %d", width, mode, n)
				}
			}
		}
	}
	m.confirmInstall = false
	m.search = false
	m.pickRouting = false
}

func testTUI() *tuiModel {
	m := &tuiModel{
		servers: []incydb.Server{
			{ID: "de-1", Name: "🇩🇪 Германия VLESS", Address: "de.example", Protocol: "VLESS", Latency: 120},
			{ID: "pl-1", Name: "🇵🇱 Польша VLESS", Address: "pl.example", Protocol: "VLESS"},
			{ID: "pl-2", Name: "🇵🇱 Польша HYSTERIA", Address: "pl.example", Protocol: "HYSTERIA2", Latency: 40},
			{ID: "us-1", Name: "🇺🇸 США", Address: "us.example", Protocol: "VLESS", Latency: 300},
		},
		lat: make([]int64, 4),
		tun: true,
	}
	m.rebuildView()
	return m
}

func typeText(m *tuiModel, s string) {
	for _, ev := range parseKeys([]byte(s)) {
		m.handleKey(ev)
	}
}

func TestSearchKeepsSelectionByID(t *testing.T) {
	m := testTUI()
	m.move(1)
	m.move(1) // cursor on pl-2
	if fi, ok := m.selected(); !ok || m.servers[fi].ID != "pl-2" {
		t.Fatal("cursor setup")
	}
	m.handleKey(tuiEvent{key: keyText, r: '/'})
	if !m.search {
		t.Fatal("search mode not entered")
	}
	typeText(m, "поль")
	if len(m.view) != 2 {
		t.Fatalf("filter view=%v", m.view)
	}
	if fi, ok := m.selected(); !ok || m.servers[fi].ID != "pl-2" {
		t.Fatalf("selection lost after filter: idx=%d", m.idx)
	}
	// Multi-token query: protocol takes part too.
	typeText(m, " hyst")
	if len(m.view) != 1 || m.servers[m.view[0]].ID != "pl-2" {
		t.Fatalf("multi-token filter: %v", m.view)
	}
	for i := 0; i < 5; i++ {
		m.handleKey(tuiEvent{key: keyBackspace})
	}
	if m.query != "поль" || len(m.view) != 2 {
		t.Fatalf("backspace: %q view=%v", m.query, m.view)
	}
	if f := m.frame(100, 20); !strings.Contains(f, "Поиск: поль") {
		t.Fatal("search prompt missing")
	}
	// Enter applies the filter and leaves search mode; the query stays visible.
	m.handleKey(tuiEvent{key: keyEnter})
	if m.search || m.query != "поль" || len(m.view) != 2 {
		t.Fatal("enter should keep the query")
	}
	if f := m.frame(100, 20); !strings.Contains(f, "«поль»") || !strings.Contains(f, "/2 из 4") {
		t.Fatal("filtered header missing")
	}
	// '/' opens search again on the current query; no matches -> hint.
	m.handleKey(tuiEvent{key: keyText, r: '/'})
	typeText(m, "zzz")
	if len(m.view) != 0 {
		t.Fatalf("expected no matches, got %v", m.view)
	}
	if f := m.frame(100, 20); !strings.Contains(f, "Ничего не найдено") {
		t.Fatal("empty search hint missing")
	}
	// Esc in search clears the filter and does not quit.
	if m.handleKey(tuiEvent{key: keyEsc}) || m.search || m.query != "" || len(m.view) != 4 {
		t.Fatal("esc in search should clear the query only")
	}
	if fi, ok := m.selected(); !ok || m.servers[fi].ID != "pl-2" {
		t.Fatal("selection should survive clearing the filter")
	}
	// q and Esc in the list still quit.
	if !m.handleKey(tuiEvent{key: keyText, r: 'q'}) || !m.handleKey(tuiEvent{key: keyEsc}) {
		t.Fatal("quit keys")
	}
	// Russian layout letters map to the same commands.
	if normalKey('а') != keyFavorite || normalKey('ы') != keySort || normalKey('м') != keyOnlyFavorites || normalKey('з') != keyPing || normalKey('й') != keyQuit {
		t.Fatal("russian layout hotkeys")
	}
}

func TestSortByPing(t *testing.T) {
	m := testTUI()
	m.lat[1] = 80 // pl-1 probed
	m.lat[3] = -1 // us-1 probe failed
	m.move(3)     // cursor on us-1
	m.handleKey(tuiEvent{key: keyText, r: 's'})
	if !m.sortPing {
		t.Fatal("sort not enabled")
	}
	// pl-2 (40), pl-1 (80), de-1 (120), us-1 (unknown last).
	want := []string{"pl-2", "pl-1", "de-1", "us-1"}
	for i, id := range want {
		if m.servers[m.view[i]].ID != id {
			t.Fatalf("order at %d: got %s want %v", i, m.servers[m.view[i]].ID, want)
		}
	}
	if fi, ok := m.selected(); !ok || m.servers[fi].ID != "us-1" {
		t.Fatal("cursor should follow us-1")
	}
	// A live probe result re-sorts without moving the cursor off us-1.
	m.lat[3] = 10
	m.rebuildView()
	if m.servers[m.view[0]].ID != "us-1" {
		t.Fatalf("probe result not re-sorted: %v", m.view)
	}
	if fi, ok := m.selected(); !ok || m.servers[fi].ID != "us-1" {
		t.Fatal("cursor moved by probe result")
	}
	// Russian layout 'ы' toggles sort back to the database order.
	m.handleKey(tuiEvent{key: keyText, r: 'ы'})
	if m.sortPing || m.servers[m.view[0]].ID != "de-1" {
		t.Fatal("sort toggle off")
	}
}

func TestFavorites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tui.json")
	m := testTUI()
	m.favPath = path
	m.fav = loadFavorites(path)
	m.move(1) // pl-1
	m.handleKey(tuiEvent{key: keyText, r: 'f'})
	if !m.fav["pl-1"] {
		t.Fatal("favorite not set")
	}
	if got := loadFavorites(path); !got["pl-1"] || len(got) != 1 {
		t.Fatalf("favorites not saved: %v", got)
	}
	if f := m.frame(100, 20); !strings.Contains(f, "★ 2") {
		t.Fatal("no star marker in the row")
	}
	m.handleKey(tuiEvent{key: keyText, r: 'v'})
	if !m.onlyFav || len(m.view) != 1 || m.servers[m.view[0]].ID != "pl-1" {
		t.Fatalf("only favorites view: %v", m.view)
	}
	if fi, ok := m.selected(); !ok || m.servers[fi].ID != "pl-1" {
		t.Fatal("selection lost in favorites view")
	}
	if f := m.frame(100, 20); !strings.Contains(f, "★ 1/1 из 4") {
		t.Fatal("favorites header marker missing")
	}
	m.handleKey(tuiEvent{key: keyText, r: 'f'})
	if len(m.view) != 0 || len(m.fav) != 0 {
		t.Fatalf("unfavorite: view=%v fav=%v", m.view, m.fav)
	}
	if got := loadFavorites(path); len(got) != 0 {
		t.Fatal("favorites not saved after removal")
	}
	if f := m.frame(100, 20); !strings.Contains(f, "Нет избранных") {
		t.Fatal("empty favorites hint missing")
	}
	m.handleKey(tuiEvent{key: keyText, r: 'v'})
	if m.onlyFav || len(m.view) != 4 {
		t.Fatal("favorites filter off")
	}
}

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
	for _, want := range []string{"ПРОФИЛЬ МАРШРУТИЗАЦИИ", "Альфа VPN", "Бета VPN", "✓", "Enter выбрать"} {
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

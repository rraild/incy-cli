package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"incy-cli/internal/incydb"
)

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

func TestReloadPreservesSelectionAcrossServerChanges(t *testing.T) {
	m := testTUI()
	m.move(3)
	m.replaceServers([]incydb.Server{m.servers[3], m.servers[0]})
	if i, ok := m.selected(); !ok || m.servers[i].ID != "us-1" || len(m.lat) != 2 {
		t.Fatal("selection or latency array lost after reorder")
	}
	m.replaceServers(nil)
	if _, ok := m.selected(); ok {
		t.Fatal("empty list has a selection")
	}
	m.replaceServers([]incydb.Server{{ID: "de-1"}, {ID: "us-1"}})
	if i, ok := m.selected(); !ok || i != 1 {
		t.Fatal("selection lost while list was empty")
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

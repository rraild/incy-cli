package cli

import (
	"regexp"
	"strings"
	"testing"

	"github.com/rivo/uniseg"
	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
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

func TestCountryFrame(t *testing.T) {
	m := testTUI()
	m.connected = &bridge.Status{Mode: "tun", ServerName: m.servers[0].Name, ServerID: m.servers[0].ID}
	frame := m.frame(130, 15)
	if strings.Count(frame, "DE Германия VLESS") != 2 || countryFlag.MatchString(frame) || strings.Contains(frame, "\x1b[41m") {
		t.Fatal("expected two plain country codes in the header and selected row")
	}
	if m.servers[0].Name != "🇩🇪 Германия VLESS" || m.connected.ServerName != m.servers[0].Name {
		t.Fatal("rendering changed the original name")
	}
}

func TestHelpLine(t *testing.T) {
	m := testTUI()
	if line := m.helpLine(140); !strings.Contains(line, "f в избранное  v фильтр") {
		t.Fatalf("favorite actions: %q", line)
	}
	for w := 24; w <= 160; w++ {
		for mode := 0; mode < 4; mode++ {
			m.search, m.confirmInstall, m.pickRouting = mode == 1, mode == 2, mode == 3
			line := m.helpLine(w)
			if uniseg.StringWidth(line) > w || strings.Contains(line, "★") || !strings.Contains(line, "Enter") || mode == 0 && !strings.Contains(line, "  q") || mode != 0 && !strings.Contains(line, "Esc") {
				t.Fatalf("width %d, mode %d: %q", w, mode, line)
			}
		}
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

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
	for _, width := range []int{10, 25, 40, 58, 79, 80, 90, 100, 132, 160} {
		for _, h := range []int{3, 6, 7, 8, 12, 25, 60} {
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
	if lines := m.helpLines(160, 3); len(lines) != 1 || !strings.Contains(lines[0], "f в избранное  v фильтр") {
		t.Fatalf("wide footer: %q", lines)
	}
	for w := 24; w <= 160; w++ {
		for mode := 0; mode < 4; mode++ {
			m.search, m.confirmInstall, m.pickRouting = mode == 1, mode == 2, mode == 3
			for limit := 1; limit <= 3; limit++ {
				lines := m.helpLines(w, limit)
				text := strings.Join(lines, " ")
				if len(lines) > limit || strings.Contains(text, "★") || !strings.Contains(text, "Enter") || mode == 0 && !strings.Contains(text, "q выход") || mode != 0 && !strings.Contains(text, "Esc") {
					t.Fatalf("width %d, mode %d: %q", w, mode, lines)
				}
				for _, line := range lines {
					if uniseg.StringWidth(line) > w {
						t.Fatalf("width %d: %q", w, line)
					}
					for _, hint := range strings.Split(line, "  ") {
						if len(strings.Fields(hint)) < 2 {
							t.Fatalf("shortcut without label in %q", line)
						}
					}
				}
			}
		}
	}
}

func TestConnectedFooter(t *testing.T) {
	m := testTUI()
	m.connected = &bridge.Status{Mode: "tun", ServerID: m.servers[0].ID, SocksPort: 10808, HTTPPort: 10809}
	m.routing = "Тестовый профиль"
	for _, width := range []int{80, 90, 100, 120} {
		frame := m.frame(width, 12)
		for _, hint := range []string{"SOCKS5 10808", "Тестовый профиль", "↑↓ выбор", "Enter отключить", "p пинг", "/ поиск", "f в избранное", "v фильтр", "s по пингу", "t профиль", "a приложения", "r обновить", "q выход"} {
			if strings.Count(frame, hint) != 1 {
				t.Fatalf("width %d: missing or repeated %q", width, hint)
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
		for _, mode := range []int{0, 1, 2, 3, 4} {
			m.apps = nil
			if mode == 4 {
				m.apps = &appPicker{view: []string{"Длинное имя программы 👨‍👩‍👧‍👦.exe"}, query: "Поиск"}
			}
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

func TestServerWindow(t *testing.T) {
	m := testTUI()
	m.fav = map[string]bool{"pl-1": true, "pl-2": true}
	m.selectByID("pl-2")
	typeText(m, "/поль\rvs")
	st := &bridge.Status{Mode: "tun", ServerID: "pl-2", ServerName: m.servers[2].Name}
	m.updateConnection(st)
	m.speedOK = true
	m.rxHistory.push(123)
	for _, key := range "dвDВ" {
		if normalKey(key) != keyIgnore {
			t.Fatalf("unexpected shortcut %c", key)
		}
	}
	m.frame(36, 16)
	frame := m.frame(120, 30)
	for _, want := range []string{surface, "›●★", "Пинг ↑", "Выбранный сервер", "pl.example", "█", "l RU/EN"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if fi, ok := m.selected(); !ok || fi != 2 || m.connected != st || m.query != "поль" || !m.onlyFav || !m.sortPing || m.rxHistory[19] != 123 {
		t.Fatal("resizing changed session or list state")
	}
	for _, key := range []tuiEvent{{key: keyText, r: 'q'}, {key: keyEsc}} {
		if !m.handleKey(key) || m.connected != st {
			t.Fatal("quitting should leave the connection alone")
		}
	}
	typeText(m, "/dв")
	if m.query != "польdв" {
		t.Fatal("search should preserve text in both keyboard layouts")
	}
}

func TestWindowFrames(t *testing.T) {
	m := testTUI()
	const label = "Москва 👨‍👩‍👧‍👦 東京\r\n\x1b[2J\x1b]0;title\a"
	m.servers[3].Name, m.idx = label, 3
	m.connected = &bridge.Status{Mode: "tun", ServerID: "us-1", ServerName: label}
	m.subs = []incydb.Subscription{{Upload: 5 << 30, Total: 50 << 30, Expire: 1}}
	m.routingList = []routingEntry{{Name: "Правила сервера"}, {ID: "work", Name: label}}
	m.speedOK = true
	row := regexp.MustCompile(`\x1b\[[0-9]+;1H`)
	for _, size := range [][2]int{{25, 6}, {26, 8}, {36, 10}, {36, 17}, {75, 16}, {94, 20}, {95, 19}, {95, 20}, {120, 30}, {160, 40}} {
		w, h := size[0], size[1]
		for mode := range 5 {
			m.search, m.confirmInstall, m.pickRouting = mode == 1, mode == 2, mode == 3
			m.apps = nil
			if mode == 4 {
				m.apps = &appPicker{view: []string{label + ".exe"}, search: true}
			}
			scroll := m.scroll
			f := m.frame(w, h)
			if mode > 1 && m.scroll != scroll {
				t.Fatal("dialog changed the underlying list position")
			}
			if strings.ContainsAny(f, "\r\n\a") || strings.Contains(f, "\x1b[2J") || strings.Contains(f, "\x1b]") {
				t.Fatal("control characters in frame")
			}
			lines := row.Split(f, -1)[1:]
			if len(lines) != h || !strings.Contains(f, "Enter") || mode > 1 && !strings.Contains(f, "Esc") {
				t.Fatalf("%dx%d, mode %d: missing rows or actions", w, h, mode)
			}
			for y, line := range lines {
				if width := uniseg.StringWidth(plainText(line)); width != w-1 {
					t.Fatalf("%dx%d, mode %d: row %d takes %d cells", w, h, mode, y, width)
				}
			}
			if mode == 0 && strings.Contains(f, "Соединение") != (w >= 95 && h >= 20) {
				t.Fatalf("sidebar at %dx%d", w, h)
			}
			if mode > 1 && w >= 120 && !strings.Contains(f, dim) {
				t.Fatal("dialog missing dimmed background")
			}
		}
	}
}

func TestDialogEdges(t *testing.T) {
	left, right := line(body, "а👨‍👩‍👧‍👦123東京б").behind(11, 2, 7)
	if left != "а " || right != " 京б" {
		t.Fatalf("wide graphemes at dialog edges: %q %q", left, right)
	}
}

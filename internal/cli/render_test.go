package cli

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/rivo/uniseg"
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
func TestKeys(t *testing.T) {
	if !reflect.DeepEqual(parseKeys([]byte("\x1b[B\x1b[A\r\npRq")), []tuiKey{keyDown, keyUp, keyEnter, keyPing, keyRefresh, keyQuit}) {
		t.Fatal("key decoding")
	}
}

func TestInstallAction(t *testing.T) {
	m := tuiModel{servers: make([]incydb.Server, 1), lat: []int64{0}, tun: true}
	if !strings.Contains(m.frame(90, 12), "i служба") || !reflect.DeepEqual(parseKeys([]byte("iI")), []tuiKey{keyInstall, keyInstall}) {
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

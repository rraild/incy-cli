package cli

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rivo/uniseg"
	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
)

func TestMetricFormatting(t *testing.T) {
	bytes := map[int64]string{
		0: "0 B", 512: "512 B", 1024: "1.0 KB", 1536: "1.5 KB",
		100 * 1024: "100 KB", 5 << 30: "5.0 GB", 1 << 40: "1.0 TB",
	}
	for in, want := range bytes {
		if got := formatBytes(in); got != want {
			t.Fatalf("formatBytes(%d)=%q want %q", in, got, want)
		}
	}
	rates := map[float64]string{
		0: "0 B/s", 512: "512 B/s", 1024: "1.0 KB/s",
		120 * 1024: "120 KB/s", 1.5 * 1024 * 1024: "1.5 MB/s", -5: "0 B/s",
	}
	for in, want := range rates {
		if got := formatRate(in); got != want {
			t.Fatalf("formatRate(%v)=%q want %q", in, got, want)
		}
	}
	durs := map[time.Duration]string{
		0: "00:00", 65 * time.Second: "01:05", 3661 * time.Second: "1:01:01",
		-3 * time.Second: "00:00",
	}
	for in, want := range durs {
		if got := formatDuration(in); got != want {
			t.Fatalf("formatDuration(%v)=%q want %q", in, got, want)
		}
	}
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	started := now.Add(-90 * time.Second).UTC().Format(time.RFC3339)
	if d, ok := connectedDuration(started, now); !ok || d != 90*time.Second {
		t.Fatalf("connectedDuration: %v %v", d, ok)
	}
	if _, ok := connectedDuration("not-a-time", now); ok {
		t.Fatal("bad StartedAt accepted")
	}
	if _, ok := connectedDuration("", now); ok {
		t.Fatal("empty StartedAt accepted")
	}
}

func TestQuotaInfo(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	exp := time.Date(2027, 1, 31, 12, 0, 0, 0, time.Local).Unix()
	m := testTUI()
	m.now = func() time.Time { return now }
	m.servers[0].Subscription = "sub-a"
	m.servers[1].Subscription = "sub-b"
	m.subs = []incydb.Subscription{
		{ID: "sub-a", Upload: 4 << 30, Download: 6 << 30, Total: 100 << 30, Expire: exp},
		{ID: "sub-b", Upload: 50 << 30, Download: 60 << 30, Total: 100 << 30, Expire: 1},
	}
	// Selected server de-1 -> sub-a: 10 GB of 100 GB, 34 days left.
	text, warn := m.quotaInfo()
	want := "Трафик 10.0 GB / 100 GB (10%) · до 31.01.2027 (34 дн.)"
	if text != want || warn {
		t.Fatalf("quota: %q warn=%v", text, warn)
	}
	// Moving the cursor switches to sub-b, which is over quota and expired.
	m.move(1)
	text, warn = m.quotaInfo()
	if !warn || !strings.Contains(text, "110 GB / 100 GB (110%)") || !strings.Contains(text, "срок истёк 01.01.1970") {
		t.Fatalf("expired quota: %q warn=%v", text, warn)
	}
	// A connected server wins over the highlighted one; milliseconds expiry.
	m.connected = &bridge.Status{ServerID: "de-1"}
	m.subs[0].Expire = time.Date(2027, 1, 31, 12, 0, 0, 0, time.Local).UnixMilli()
	text, warn = m.quotaInfo()
	if warn || text != want {
		t.Fatalf("connected quota: %q warn=%v", text, warn)
	}
	// Unlimited traffic, no expiry.
	m.subs = []incydb.Subscription{{ID: "sub-a", Upload: 1 << 20, Download: 3 << 20}}
	if text, warn := m.quotaInfo(); text != "Трафик 4.0 MB" || warn {
		t.Fatalf("unlimited quota: %q warn=%v", text, warn)
	}
	// Unknown subscription data renders nothing; a single unlinked one applies.
	m.subs = []incydb.Subscription{{ID: "other"}}
	if text, warn := m.quotaInfo(); text != "" || warn {
		t.Fatalf("empty quota: %q warn=%v", text, warn)
	}
	m.subs = []incydb.Subscription{{ID: "other", Upload: 1024}}
	m.servers[0].Subscription = "sub-a"
	m.connected = nil
	if text, _ := m.quotaInfo(); text != "Трафик 1.0 KB" {
		t.Fatalf("single subscription fallback: %q", text)
	}
}

func TestConnectedFrameMetrics(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	m := testTUI()
	m.now = func() time.Time { return now }
	m.connected = &bridge.Status{
		Mode: "tun", ServerID: "pl-2", ServerName: "🇵🇱 Польша HYSTERIA",
		SocksPort: 10808, HTTPPort: 10809,
		StartedAt: now.Add(-90 * time.Second).Format(time.RFC3339),
	}
	m.speedOK, m.speedIn, m.speedOut = true, 1.5*1024*1024, 120*1024
	m.routing = "EVPN Routing"
	m.servers[1].Subscription = "sub-a"
	m.subs = []incydb.Subscription{{ID: "sub-a", Upload: 1024, Download: 1024, Total: 4096}}
	f := m.frame(120, 20)
	for _, want := range []string{"↓ 1.5 MB/s", "↑ 120 KB/s", "подключено 01:30", "SOCKS5 10808", "HTTP 10809", "Профиль INCY · EVPN Routing", "Трафик 2.0 KB / 4.0 KB (50%)"} {
		if !strings.Contains(f, want) {
			t.Fatalf("connected frame missing %q", want)
		}
	}
	// Layout still fits narrow terminals without wrapping.
	vt := regexp.MustCompile("\\x1b\\[[0-9;]*[mKJ]")
	row := regexp.MustCompile("\\x1b\\[[0-9]+;1H")
	for _, width := range []int{25, 40, 79, 100} {
		f := m.frame(width, 12)
		for _, line := range row.Split(f, -1)[1:] {
			if n := uniseg.StringWidth(vt.ReplaceAllString(line, "")); n >= width {
				t.Fatalf("width=%d line too wide: %d", width, n)
			}
		}
	}
	// Expired/exhausted quota uses the warning style.
	m.subs[0].Total = 1024
	m.connected.StartedAt = "bad"
	f = m.frame(120, 20)
	if !strings.Contains(f, warning) || strings.Contains(f, "подключено") {
		t.Fatal("warning style or missing timer suppression")
	}
}

func TestSampleSpeed(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.Local)
	m := testTUI()
	m.now = func() time.Time { return now }
	var rx, tx uint64 = 1000, 500
	ok := true
	m.bytesOf = func(name string) (uint64, uint64, bool) {
		if name != bridge.TUNName {
			t.Fatalf("unexpected interface %q", name)
		}
		return rx, tx, ok
	}
	if m.sampleSpeed() {
		t.Fatal("disconnected should not request a repaint")
	}
	m.connected = &bridge.Status{Mode: "tun"}
	if !m.sampleSpeed() || !m.speedOK || m.speedIn != 0 || m.speedOut != 0 {
		t.Fatalf("first sample: ok=%v in=%v out=%v", m.speedOK, m.speedIn, m.speedOut)
	}
	now = now.Add(2 * time.Second)
	rx, tx = 1000+4096, 500+1024
	if !m.sampleSpeed() || m.speedIn != 2048 || m.speedOut != 512 {
		t.Fatalf("second sample: in=%v out=%v", m.speedIn, m.speedOut)
	}
	if m.rxHistory[19] != 2048 || m.txHistory[19] != 512 {
		t.Fatal("graphs did not receive both rates")
	}
	// Counter reset (adapter recreated) zeroes the rate instead of underflowing.
	now = now.Add(time.Second)
	rx, tx = 100, 50
	m.sampleSpeed()
	if m.speedIn != 0 || m.speedOut != 0 || m.rxHistory != (rateSeries{}) || m.txHistory != (rateSeries{}) {
		t.Fatalf("reset sample: in=%v out=%v", m.speedIn, m.speedOut)
	}
	// No adapter: timer still ticks, speed hidden.
	ok = false
	if !m.sampleSpeed() || m.speedOK {
		t.Fatalf("missing adapter: ok=%v speedOK=%v", m.sampleSpeed(), m.speedOK)
	}
	// Proxy mode has no TUN counters.
	m.connected.Mode = "proxy"
	if !m.sampleSpeed() || m.speedOK {
		t.Fatal("proxy mode should hide speed")
	}
}

func TestRateHistory(t *testing.T) {
	m := testTUI()
	st := bridge.Status{ServerID: "de-1", Mode: "tun", PID: 123}
	m.updateConnection(&st)
	for i := 1; i <= 21; i++ {
		m.rxHistory.push(float64(i))
		m.txHistory.push(float64(21 - i))
	}
	m.prevBytes, m.speedOK = true, true
	fresh := st
	if m.updateConnection(&fresh) || m.rxHistory[0] != 2 || m.rxHistory[19] != 21 || m.txHistory.graph(2) != "█·" {
		t.Fatal("history should keep the last 20 samples across status reads")
	}
	for _, next := range []*bridge.Status{{ServerID: "pl-1", Mode: "tun", PID: 123}, {ServerID: "pl-1", Mode: "tun", PID: 456}, nil} {
		m.rxHistory.push(1)
		m.txHistory.push(1)
		if !m.updateConnection(next) || m.prevBytes || m.speedOK || m.rxHistory != (rateSeries{}) || m.txHistory != (rateSeries{}) {
			t.Fatal("rates carried over into another session")
		}
	}
}

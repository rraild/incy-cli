package cli

import (
	"strings"
	"testing"
)

func TestDisplayServerNameUsesCountryCodes(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"Германия VLESS", "DE Германия VLESS"},
		{"Польша HYSTERIA", "PL Польша HYSTERIA"},
		{"Нидерланды WL", "NL Нидерланды WL"},
		{"  🇸🇪 Швеция VLESS  ", "SE Швеция VLESS"},
		{"🇵🇱 Варшава 🇯🇵 東京", "PL Варшава JP 東京"},
		{"🇳🇱Амстердам", "NL Амстердам"},
		{"🇩🇪 DE Berlin", "DE Berlin"},
		{"DE 🇩🇪", "DE"},
		{"гЕРмания-2", "DE гЕРмания-2"},
		{"Германия 🇩🇪 VLESS", "Германия DE VLESS"},
		{"🇫🇷 Германия", "FR Германия"},
		{"Антарктика", "AQ Антарктика"},
		{"United States·1", "US United States·1"},
		{"USAble", "USAble"},
		{"⚡ Авто VLESS", "⚡ Авто VLESS"},
	} {
		if got := displayServerName(tc.name); got != tc.want {
			t.Errorf("displayServerName(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDisplayServerNameStripsTerminalSequences(t *testing.T) {
	got := displayServerName("Germany\x1b[2J VLESS")
	if strings.Contains(got, "\x1b") || strings.Contains(got, "[2J") {
		t.Fatalf("control sequence kept: %q", got)
	}
}

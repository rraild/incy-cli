package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMobileEnter(t *testing.T) {
	for _, mode := range []string{"switch", "offline", "wrong profile label", "changed row", "busy", "other VPN"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir, _ := mobileStore()
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			const catalog = `[{"id":"` + testVPNID + `","subscriptionId":"` + testShortcutID + `","name":"First","fullConfigJson":"{}"},{"id":"` + testShortcutID + `","subscriptionId":"` + testShortcutID + `","name":"🇸🇪 Тест","fullConfigJson":"{}"}]`
			path := filepath.Join(dir, "saved_configs.json")
			if os.WriteFile(path, []byte(catalog), 0600) != nil || writeMobileValue(dir, selectionID, testVPNID) != nil || writeMobileValue(dir, selectionFingerprint, testShortcutID+":fullconfig:first") != nil {
				t.Fatal("fixture")
			}
			connected := mode != "offline"
			name := "First"
			stops, starts, quits := 0, 0, 0
			run := mobileRunner(func(path string, a ...string) (string, error) {
				switch path + " " + strings.Join(a, " ") {
				case shortcuts + " list --show-identifiers", scutil + " --nc statistics " + testVPNID:
					return "", nil
				case scutil + " --nc list":
					if mode == "other VPN" {
						return testVPNLine + "\n" + testOtherLine, nil
					}
					if !connected {
						return strings.Replace(testVPNLine, "Connected", "Disconnected", 1), nil
					}
					return testVPNLine, nil
				case scutil + " --nc show " + testVPNID:
					return ` xray_config : {"remarks":"` + name + `","private":"never print"}`, nil
				case "/usr/bin/osascript -l JavaScript -e " + quitMobile:
					quits++
					if mode == "busy" {
						return "busy", nil
					}
					return "ok\n", nil
				case scutil + " --nc stop " + testVPNID:
					stops++
					connected = false
					return "", nil
				case "/usr/bin/open -gj -b llc.itdev.incy incy://connect":
					if connected {
						t.Fatal("launched before disconnect")
					}
					starts++
					connected = true
					rows, err := mobileServers()
					if err != nil {
						t.Fatal(err)
					}
					idx := 1
					if starts == 2 {
						idx = 0
					}
					if !selectionMatches(dir, rows[idx]) {
						t.Fatal("selection not saved before launch")
					}
					if mode != "wrong profile label" {
						name = rows[idx].Name
					}
					return "", nil
				}
				t.Fatal("unexpected command", path)
				return "", nil
			})
			var m mobileView
			m.reload(run)
			if m.row != 1 {
				t.Fatal("initial selection")
			}
			m.handle(run, tuiEvent{key: keyDown})
			if mode == "changed row" {
				if err := os.WriteFile(path, []byte(strings.ReplaceAll(catalog, "Тест", "Другой")), 0600); err != nil {
					t.Fatal(err)
				}
			}
			m.handle(run, tuiEvent{key: keyEnter})
			if m.confirm || m.row != 2 || !connected || strings.Contains(m.message, "never print") {
				t.Fatal("invalid state")
			}
			switch mode {
			case "switch", "offline":
				m.handle(run, tuiEvent{key: keyEnter})
				if starts != 1 || quits != 1 || (mode == "offline" && stops != 0) || (mode == "switch" && stops != 1) || !m.catalog[1].Selected || name != "🇸🇪 Тест" || !strings.HasPrefix(m.message, "Подключено") {
					t.Fatal("failed one-key connection")
				}
			case "wrong profile label":
				if starts != 2 || stops != 2 || !m.catalog[0].Selected || !strings.Contains(m.message, "восстановлено") {
					t.Fatal("rollback failed")
				}
			default:
				if starts+stops != 0 || !m.catalog[0].Selected || m.message == "" {
					t.Fatal("unsafe switch")
				}
			}
		})
	}
}

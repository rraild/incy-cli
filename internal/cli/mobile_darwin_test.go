package cli

import (
	"errors"
	"strings"
	"testing"
)

const testVPNID = "12345678-1234-1234-1234-123456789ABC"
const testShortcutID = "22222222-1234-1234-1234-123456789ABC"
const testVPNLine = `* (Connected)      ` + testVPNID + ` VPN (llc.itdev.incy) "Custom name"  [VPN:llc.itdev.incy]`
const testOtherLine = `* (Connected)      ` + testShortcutID + ` VPN (other.app) "INCY" [VPN:other.app]`

func TestMobileProfile(t *testing.T) {
	for _, list := range []string{"", testOtherLine, testVPNLine + "\n" + testVPNLine, strings.Replace(testVPNLine, "[VPN:llc.itdev.incy]", "[VPN:other]", 1), strings.TrimPrefix(testVPNLine, "*"), strings.Replace(testVPNLine, testVPNID, "invalid", 1)} {
		if _, err := parseMobileVPN(list); err == nil {
			t.Errorf("unsafe profile matched: %q", list)
		}
	}
	run := mobileRunner(func(path string, args ...string) (string, error) {
		if path != scutil {
			t.Fatal(path)
		}
		switch strings.Join(args, " ") {
		case "--nc list":
			return testOtherLine + "\n" + testVPNLine, nil
		case "--nc statistics " + testVPNID:
			return "VPN : <dictionary> {\n  BytesIn : 4294967296\n  BytesOut : 0\n}", nil
		default:
			t.Fatal(args)
			return "", nil
		}
	})
	v, err := run.status()
	if err != nil || v.id != testVPNID || !v.stats || v.in != 4294967296 || v.out != 0 || !v.otherActive {
		t.Fatal(v, err)
	}
}

func TestMobileChange(t *testing.T) {
	off := strings.Replace(testVPNLine, "Connected", "Disconnected", 1)
	ts := strings.ReplaceAll(testOtherLine, "other.app", "io.tailscale.ipn.macos")
	standalone := strings.ReplaceAll(ts, "ipn.macos", "ipn.macsys")
	for _, tc := range []struct {
		list       string
		on         bool
		id, action string
		fail       bool
	}{
		{testVPNLine, true, "", "", false}, {off, false, "", "", false},
		{testVPNLine, false, testVPNID, "stop", false}, {off, true, "", "start", false},
		{testVPNLine, false, testShortcutID, "", true}, {testOtherLine, false, "", "", true},
		{testOtherLine + "\n" + off, true, "", "", true},
		{ts + "\n" + off, true, "", "start", false},
		{off + "\n" + standalone, true, "", "start", false},
		{testVPNLine + "\n" + ts, false, "", "stop", false},
		{ts, false, "", "", true},
		{testOtherLine + "\n" + ts + "\n" + off, true, "", "", true},
		{strings.Replace(testOtherLine, "INCY", "Tailscale", 1) + "\n" + off, true, "", "", true},
		{strings.Replace(ts, "io.tailscale.ipn.macos", "other.app", 1) + "\n" + off, true, "", "", true},
		{strings.Replace(ts, "[VPN:io.tailscale.ipn.macos]", "[VPN:other.app]", 1) + "\n" + off, true, "", "", true},
		{strings.Replace(testVPNLine, "Connected", "Connecting", 1), false, "", "", true},
	} {
		calls := 0
		run := mobileRunner(func(path string, args ...string) (string, error) {
			if path != scutil {
				t.Fatal(path)
			}
			if strings.Join(args, " ") == "--nc list" {
				return tc.list, nil
			}
			calls++
			if strings.Join(args, " ") != "--nc "+tc.action+" "+testVPNID {
				t.Fatal(args)
			}
			return "", nil
		})
		_, err := run.change(tc.on, mobileShortcut{}, tc.id)
		if (err != nil) != tc.fail || (calls == 1) != (tc.action != "") || calls > 1 {
			t.Errorf("%+v calls=%d err=%v", tc, calls, err)
		}
	}
}

func TestMobileShortcut(t *testing.T) {
	const row = "INCY: Тест (" + testShortcutID + ")\n"
	list := "Other (" + testVPNID + ")\nINCY: https://example.test/ (" + testVPNID + ")\n" + row
	started := 0
	run := mobileRunner(func(path string, args ...string) (string, error) {
		switch path + " " + strings.Join(args, " ") {
		case scutil + " --nc list":
			return testVPNLine, nil
		case shortcuts + " list --show-identifiers":
			return list, nil
		case shortcuts + " run " + testShortcutID:
			started++
			return "", nil
		default:
			t.Fatal(path, args)
			return "", nil
		}
	})
	servers, err := run.listShortcuts(false)
	if err != nil || len(servers) != 1 || servers[0].label() != "Тест" {
		t.Fatal(servers, err)
	}
	if _, err = run.change(true, servers[0], testVPNID); err != nil {
		t.Fatal(err)
	}
	for _, s := range []mobileShortcut{{name: "INCY: Тес"}, {name: "Other"}, {name: "INCY: Тест", id: testVPNID}} {
		if _, err = run.change(true, s, ""); err == nil {
			t.Fatal(s)
		}
	}
	list += row
	if _, err = run.change(true, servers[0], ""); err == nil || started != 1 {
		t.Fatal("ambiguous shortcut executed")
	}
}

func TestMobilePicker(t *testing.T) {
	const row = pickerName + " (" + testShortcutID + ")\n"
	list := "INCY: Выбрать сервер (" + testVPNID + ")\n" + pickerName + " 2 (" + testVPNID + ")\n"
	started, opened := 0, 0
	run := mobileRunner(func(path string, args ...string) (string, error) {
		switch path + " " + strings.Join(args, " ") {
		case "/usr/bin/open -b llc.itdev.incy":
			opened++
			return "", nil
		case shortcuts + " list --show-identifiers":
			return list, nil
		case scutil + " --nc list":
			return testVPNLine, nil
		case scutil + " --nc statistics " + testVPNID:
			return "", nil
		case shortcuts + " run " + testShortcutID:
			started++
			return "", nil
		default:
			t.Fatal(path, args)
			return "", nil
		}
	})
	pick := mobileShortcut{name: pickerName}
	if _, err := run.change(true, pick, ""); err == nil {
		t.Fatal("missing picker matched")
	}
	list += row
	var m mobileView
	m.reload(run)
	if len(m.servers) != 1 || !strings.Contains(m.frame(70, 12), "Выбрать сервер в приложении INCY") {
		t.Fatal("missing picker row")
	}
	m.handle(run, tuiEvent{key: keyDown})
	m.handle(run, tuiEvent{key: keyEnter})
	if m.confirm || opened != 1 || started != 0 {
		t.Fatal("picker must only open the app")
	}
	m.handle(run, tuiEvent{key: keyDown})
	m.handle(run, tuiEvent{key: keyEnter})
	if !m.confirm || started != 0 {
		t.Fatal("named shortcut requires confirmation")
	}
	m.handle(run, tuiEvent{key: keyEsc})
	if _, err := run.change(true, pick, ""); err != nil {
		t.Fatal(err)
	}
	if started != 1 {
		t.Fatal("picker did not run")
	}
	list += row
	if _, err := run.change(true, pick, ""); err == nil || started != 1 {
		t.Fatal("duplicate picker executed")
	}
}

func TestMobileTUI(t *testing.T) {
	run := mobileRunner(func(path string, args ...string) (string, error) {
		if path == scutil && strings.Join(args, " ") == "--nc list" {
			return testVPNLine, nil
		}
		if path == shortcuts && args[0] == "list" || path == scutil && args[1] == "statistics" {
			return "", errors.New("unavailable")
		}
		t.Fatal("unexpected action", path, args)
		return "", nil
	})
	var m mobileView
	m.reload(run)
	if m.vpn.stats || !strings.Contains(m.frame(60, 12), "Connected") || !strings.Contains(m.frame(18, 4), "q") {
		t.Fatal("bad frame")
	}
	if m.handle(run, tuiEvent{key: keyEnter}) || !m.confirm {
		t.Fatal("confirmation missing")
	}
	if m.handle(run, tuiEvent{key: keyEsc}) || m.confirm {
		t.Fatal("failed to cancel")
	}
	if !m.handle(run, tuiEvent{key: keyText, r: 'й'}) {
		t.Fatal("quit ignored")
	}
}

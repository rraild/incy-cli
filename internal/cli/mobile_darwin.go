package cli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"incy-cli/internal/bridge"
)

const (
	scutil       = "/usr/sbin/scutil"
	shortcuts    = "/usr/bin/shortcuts"
	mobileUsage  = "usage: incy-cli mobile [tui|status [--ip]|open|pick [--shortcut]|on [name]|off|ls [--json]|shortcuts]"
	pickerName   = "INCY Выбрать сервер"
	serverPrefix = "INCY: "
	uuidPattern  = `[0-9a-fA-F]{8}-(?:[0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}`
)

var (
	// Match the provider in both system fields. The quoted name is user-defined.
	incyService   = regexp.MustCompile(`^\s*\*\s+\(([A-Za-z ]+)\)\s+(` + uuidPattern + `)\s+VPN\s+\(llc\.itdev\.incy\)\s+".*"\s+\[VPN:llc\.itdev\.incy\]\s*$`)
	activeService = regexp.MustCompile(`^\s*\*?\s*\((Connected|Connecting|Disconnecting|Reasserting)\)`)
	// Tailscale can coexist with INCY. Verify the provider in both fields,
	// never the user-editable service name. Only INCY's UUID is actionable.
	tailscaleService = regexp.MustCompile(`^\s*\*?\s*\([A-Za-z ]+\)\s+` + uuidPattern + `\s+VPN\s+\((io\.tailscale\.ipn\.(?:macos|macsys))\)\s+".*"\s+\[VPN:([^\]]+)\]\s*$`)
	trafficField     = regexp.MustCompile(`(?m)^\s*Bytes(In|Out)\s*:\s*([0-9]+)\s*$`)
	shortcutLine     = regexp.MustCompile(`^(.+) \((` + uuidPattern + `)\)$`)
)

type mobileVPN struct {
	id, state   string
	otherActive bool
	in, out     int64
	stats       bool
}

func parseMobileVPN(list string) (mobileVPN, error) {
	var vpn mobileVPN
	for line := range strings.SplitSeq(list, "\n") {
		m := incyService.FindStringSubmatch(line)
		if m == nil {
			if ts := tailscaleService.FindStringSubmatch(line); ts != nil && ts[1] == ts[2] {
				continue
			}
			vpn.otherActive = vpn.otherActive || activeService.MatchString(line)
			continue
		}
		if vpn.id != "" {
			return mobileVPN{}, errors.New("multiple INCY VPN profiles; select one in macOS settings")
		}
		vpn.id, vpn.state = m[2], m[1]
	}
	if vpn.id == "" {
		return mobileVPN{}, errors.New("open INCY and allow its VPN configuration in macOS first")
	}
	return vpn, nil
}

// Keep scutil dictionaries and Shortcuts output out of errors and terminal logs.
type mobileRunner func(string, ...string) (string, error)

func runMobileTool(path string, args ...string) (string, error) {
	limit := 4 * time.Second
	if path == shortcuts && args[0] == "run" {
		limit = 2 * time.Minute // An interactive shortcut can wait for server selection.
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = time.Second
	b, err := cmd.Output()
	if err != nil {
		if path == shortcuts && args[0] == "run" {
			return "", errors.New("shortcut failed or cancelled; use mobile pick to select in INCY")
		}
		return "", errors.New("macOS command failed; check the INCY app and permissions")
	}
	return string(b), nil
}

func (run mobileRunner) openApp() error {
	_, err := run("/usr/bin/open", "-b", "llc.itdev.incy")
	return err
}

func (run mobileRunner) profile() (mobileVPN, error) {
	list, err := run(scutil, "--nc", "list")
	if err != nil {
		return mobileVPN{}, err
	}
	return parseMobileVPN(list)
}

func (run mobileRunner) status() (mobileVPN, error) {
	v, err := run.profile()
	if err != nil || v.state != "Connected" {
		return v, err
	}
	if data, err := run(scutil, "--nc", "statistics", v.id); err == nil {
		counts := map[string]int64{}
		for _, m := range trafficField.FindAllStringSubmatch(data, -1) {
			if n, err := strconv.ParseInt(m[2], 10, 64); err == nil {
				counts[m[1]] = n
			}
		}
		v.in, v.out, v.stats = counts["In"], counts["Out"], len(counts) == 2
	}
	return v, nil
}

// Keep the full Shortcuts name for identity. A fixed server named like the
// interactive picker must never be used in its place.
type mobileShortcut struct{ name, id string }

func (s mobileShortcut) label() string {
	return strings.TrimPrefix(s.name, serverPrefix)
}

// A saved shortcut can refer to an App Intent macOS cannot resolve.
// Only look up the experimental picker when explicitly requested.
func (run mobileRunner) listShortcuts(pickerOnly bool) ([]mobileShortcut, error) {
	text, err := run(shortcuts, "list", "--show-identifiers")
	if err != nil {
		return nil, err
	}
	var result []mobileShortcut
	for line := range strings.SplitSeq(text, "\n") {
		m := shortcutLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if pickerOnly {
			if m[1] != pickerName {
				continue
			}
		} else {
			name, ok := strings.CutPrefix(m[1], serverPrefix)
			if !ok || name == "" || name != plainText(name) || strings.TrimSpace(name) != name || strings.Contains(name, "://") || strings.HasPrefix(name, "-") {
				continue
			}
		}
		result = append(result, mobileShortcut{m[1], m[2]})
	}
	return result, nil
}

func (run mobileRunner) serverID(name string) (string, error) {
	servers, err := run.listShortcuts(name == pickerName)
	if err != nil {
		return "", err
	}
	var id string
	for _, s := range servers {
		if s.name == name {
			if id != "" {
				return "", errors.New("duplicate INCY shortcut name")
			}
			id = s.id
		}
	}
	if id == "" {
		if name == pickerName {
			return "", errors.New("add '" + pickerName + "' in Shortcuts first (INCY → Connect to Server → Ask Each Time)")
		}
		return "", errors.New("create a shortcut named 'INCY: <name>' with INCY's Connect to Server action")
	}
	return id, nil
}

// Re-read the profile immediately before a change. Never select a VPN by its
// display name, or issue a toggle based on a stale view of the connection.
func (run mobileRunner) change(on bool, selection mobileShortcut, expectedID string) (string, error) {
	var shortcut string
	if selection.name != "" {
		id, err := run.serverID(selection.name)
		if err != nil {
			return "", err
		}
		if selection.id != "" && selection.id != id {
			return "", errors.New("shortcut changed; refresh first")
		}
		shortcut = id
	}
	v, err := run.profile()
	if err != nil {
		return "", err
	}
	if expectedID != "" && expectedID != v.id {
		return "", errors.New("INCY profile changed; refresh first")
	}
	if v.state != "Connected" && v.state != "Disconnected" {
		return "", errors.New("VPN is changing state; check mobile status")
	}
	if (v.state == "Connected") == on && shortcut == "" {
		return v.state, nil
	}
	if on && v.otherActive {
		return "", errors.New("another VPN is active; check macOS settings")
	}
	if shortcut != "" {
		_, err = run(shortcuts, "run", shortcut)
	} else {
		action := "stop"
		if on {
			action = "start"
		}
		var output string
		output, err = run(scutil, "--nc", action, v.id)
		if err == nil && strings.TrimSpace(output) != "" {
			return "", errors.New("unexpected scutil response; check mobile status")
		}
	}
	if err != nil {
		return "", err
	}
	return "request sent; check mobile status", nil
}

func cmdMobile(args []string) (int, error) {
	if len(args) == 0 {
		args = []string{"status"}
		if isTTY() {
			args[0] = "tui"
		}
	}
	if args[0] == "--help" || args[0] == "-h" {
		fmt.Println(mobileUsage)
		return 0, nil
	}
	if !mobileInstalled() {
		return 1, errors.New("INCY for iPhone/iPad not found in Applications")
	}
	run := mobileRunner(runMobileTool)
	switch {
	case args[0] == "tui" && len(args) == 1:
		return run.tui()
	case (args[0] == "open" || args[0] == "pick") && len(args) == 1:
		if err := run.openApp(); err != nil {
			return 1, err
		}
		if args[0] == "pick" {
			fmt.Println("Select a server in the INCY app on this Mac.")
		}
	case args[0] == "status" && (len(args) == 1 || len(args) == 2 && args[1] == "--ip"):
		v, err := run.status()
		if err != nil {
			return 1, err
		}
		fmt.Println("INCY mobile (macOS VPN):", v.state)
		if v.stats {
			fmt.Printf("  received: %s  sent: %s\n", formatBytes(v.in), formatBytes(v.out))
		}
		if len(args) == 2 && v.state == "Connected" {
			ip, err := bridge.PublicIP("", 10*time.Second)
			if err != nil {
				return 1, err
			}
			fmt.Println("  public IP (system route):", ip)
		}
	case args[0] == "ls" && (len(args) == 1 || len(args) == 2 && args[1] == "--json"):
		return printMobileServers(len(args) == 2)
	case args[0] == "shortcuts" && len(args) == 1:
		servers, err := run.listShortcuts(false)
		if err != nil {
			return 1, err
		}
		if len(servers) == 0 {
			fmt.Println("No named server shortcuts. Use mobile pick to select in INCY.")
		}
		for _, s := range servers {
			fmt.Println(s.label())
		}
	case args[0] == "on", args[0] == "off" && len(args) == 1, args[0] == "pick" && len(args) == 2 && args[1] == "--shortcut":
		var selection mobileShortcut
		if args[0] == "pick" {
			selection.name = pickerName
		} else if len(args) > 1 {
			name := strings.TrimSpace(strings.Join(args[1:], " "))
			if name == "" || strings.HasPrefix(name, "-") {
				return 2, errors.New(mobileUsage)
			}
			selection.name = serverPrefix + name
		}
		msg, err := run.change(args[0] != "off", selection, "")
		if err != nil {
			return 1, err
		}
		fmt.Println("INCY mobile:", msg)
	default:
		return 2, errors.New(mobileUsage)
	}
	return 0, nil
}

// Package cli implements the incy command surface.
package cli

import (
	"fmt"
	"os"

	"incy-cli/internal/bridge"
)

// Version is set by the release build.
var Version = "dev"

// Run dispatches one CLI invocation and returns the exit code.
func Run(args []string) (int, error) {
	if len(args) == 0 {
		if isTTY() {
			code, err := cmdTUI(nil)
			if err != nil && err != errQuitting && bridge.DefaultTUN {
				// A window opened from Explorer closes when the process exits.
				fmt.Fprintln(os.Stderr, "Не удалось открыть incy-cli:", err)
				fmt.Fprintln(os.Stderr, "Проверь установку INCY Desktop и добавь подписку в приложении.")
				fmt.Fprintln(os.Stderr, "Нажми Enter для выхода.")
				_, _ = fmt.Scanln()
				return code, nil
			}
			return code, err
		}
		usage(os.Stdout)
		return 0, nil
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "version", "--version", "-v":
		fmt.Println("incy-cli", Version)
		return 0, nil
	case "__service":
		if err := bridge.RunService(); err != nil {
			return 1, err
		}
		return 0, nil
	case "service":
		action := "status"
		if len(rest) > 1 {
			return 2, fmt.Errorf("usage: incy-cli service [install|check|status|refresh|remove]")
		}
		if len(rest) == 1 {
			action = rest[0]
		}
		if err := bridge.ServiceCommand(action, os.Stdout); err != nil {
			return 1, err
		}
		return 0, nil
	case "__daemon":
		return runDaemon(rest)
	case "gateway", "relay":
		if cmd == "gateway" && len(rest) == 2 && rest[0] == "sync" {
			return syncGateway(rest[1])
		}
		return cmdGateway(cmd, rest)
	case "mobile":
		return cmdMobile(rest)
	case "__probe":
		return cmdProbe(rest)
	case "--proxy":
		return cmdTUI(args)
	case "tui":
		return cmdTUI(rest)
	case "ls", "servers":
		return cmdLS(rest)
	case "use":
		return cmdUse(rest)
	case "on", "connect":
		return cmdOn(rest)
	case "off", "disconnect":
		return cmdOff(rest)
	case "quit":
		return cmdQuit(rest)
	case "route":
		return cmdRoute(rest)
	case "apps":
		return cmdApps(rest)
	case "lang":
		return cmdLang(tuiStorePath(), rest)
	case "status":
		return cmdStatus(rest)
	case "ping":
		return cmdPing(rest)
	case "sub", "subs", "subscriptions":
		return cmdSub(rest)
	case "import":
		return cmdImport(rest)
	case "doctor":
		return cmdDoctor(rest)
	case "update":
		return cmdUpdate(rest)
	case "help", "-h", "--help":
		usage(os.Stdout)
		return 0, nil
	default:
		usage(os.Stderr)
		return 2, fmt.Errorf("unknown command: %s", cmd)
	}
}

func usage(w *os.File) {
	fmt.Fprint(w, `incy-cli — terminal control for INCY VPN

Usage:
  incy-cli [tui] [--proxy]    interactive server picker (Windows defaults to TUN)
  incy-cli lang [ru|en]       show or set the menu language (Russian or English)
  incy-cli ls                 list servers
  incy-cli use <server>       change the app's selected server
  incy-cli on [server]        Windows: TUN; Linux/macOS: local SOCKS5 + HTTP
  incy-cli on --proxy [name]  local SOCKS5 + HTTP only
  incy-cli mobile [status [--ip]|tui|open|on|off]
                              macOS: manage the iPhone/iPad app's system VPN
  incy-cli mobile ls [--json] list saved servers, selection and cached latency
  incy-cli mobile shortcuts   list named INCY server shortcuts
  incy-cli mobile pick        open INCY for manual server selection on the Mac
  incy-cli mobile pick --shortcut  try the experimental Apple shortcut
  incy-cli mobile on <name>   run the matching shortcut by exact name
  incy-cli gateway --config FILE --socket PATH
                              Linux: foreground gateway on a private Unix socket
  incy-cli gateway sync HOST  send Desktop proxy profiles to a trusted Linux SSH host
  incy-cli gateway import     Linux: read private catalog from stdin (used by sync)
  incy-cli gateway --check --socket PATH
                              Linux: check the gateway's SOCKS5 handshake
  incy-cli relay --socket PATH [--port 18081] [--container]
                              Linux: forward TCP to the gateway (default: loopback only)
  incy-cli relay --check [--port 18081]
                              Linux: check SOCKS5 through a local relay
  incy-cli off                disconnect the CLI tunnel or proxy, keep TUI open
  incy-cli quit               close all your CLI menus and stop the CLI tunnel and proxy
                              Leaves Desktop, macOS mobile VPN and shared gateway running.
  incy-cli route [domain]    show the INCY routing profile or test a domain offline
  incy-cli apps [list|on|off] list or toggle Desktop per-app VPN exclusions
  incy-cli apps bypass        switch an existing Desktop list to bypass and enable it
  incy-cli apps running       list accessible running executables
  incy-cli apps installed     list detected installed executables
  incy-cli apps add [--name|--path] <app>...   name, absolute path or folder ending in /
  incy-cli apps remove <app>...                remove exact entries from apps
                              Reconnect; for a Windows service refresh profiles first.
  incy-cli status [--ip]      show adapter, ports and optional public IP
  incy-cli ping [server]      measure latency
  incy-cli sub                list subscriptions with short IDs
  incy-cli sub add <url>      send a subscription to INCY Desktop
  incy-cli sub refresh [all|<n>|<id-prefix>|<name>]
                       [--dry-run] [--replace-groups] [--allow-partial]
                              update servers and quota from the provider
                              (close Desktop and disconnect CLI first; default: all enabled)
  incy-cli import <data>      send a subscription to the app
  incy-cli service [action]   install, status, check, refresh, remove (Windows)
  incy-cli --version          show the installed client version
  incy-cli update [--install|--rollback]
                              check GitHub Releases, verify SHA-256 and update this binary
  TUI checks daily at launch and installs newer stable releases in the background.
  Set INCY_CLI_AUTO_UPDATE=0 to disable automatic checks and installation.
  incy-cli doctor             check installation and runtime

Match a server by id prefix, name or substring.
Linux/macOS: configure applications to use the loopback ports shown by status.
  Linux with the standard gateway and no Desktop database: tui, ls, status
  and doctor show the shared proxy. After sync, arrows and Enter or on <number>
  switch the shared gateway; r reloads the list, q leaves it running.
  macOS with only the iPhone/iPad app: tui and status use the system VPN.
  Enter on a saved server connects through INCY in the background.
  Use mobile off to disconnect. Plain off only stops the CLI.
  For custom Desktop locations set INCY_DATA_DIR, INCY_PREFS_DIR, INCY_CORE_DIR
  to absolute directories containing incy.db, preferences.json and libincycore.
TUI: arrows to move, Enter to connect / switch / disconnect, p to ping,
     r to reload, q or Esc to quit and leave the connection running.
     / search, f favorite, v only favorites, s sort by ping,
     t routing profile (also changes the selection in INCY Desktop).
     l switch language (RU/EN), i install the Windows service or refresh its profiles.
     a Per App Proxy: ←/→ processes, installed, path;
     e toggle, Space select, m name/path, + manual, Enter save.
     Shortcuts also work on a Russian keyboard layout outside text fields.
     At 95 columns by 20 rows or larger, the Desktop view shows panels for
     the connection, selected server and available subscription details.
     Windows TUN shows live speeds and graphs next to the server list.
Subscriptions: sub refresh --dry-run downloads and previews changes on a copy.
     --replace-groups permits removing Desktop balancers; --allow-partial
     permits skipping invalid or unsupported links. Both are opt-in.
`)
}

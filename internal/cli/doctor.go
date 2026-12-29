package cli

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"incy-cli/internal/bridge"
	"incy-cli/internal/paths"
)

// cmdDoctor diagnoses the whole installation.
func cmdDoctor(args []string) (int, error) {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.Parse(args)

	p := paths.Detect()
	if socket := defaultGateway(); socket != "" && bridge.ReadStatus() == nil {
		section("Linux · shared proxy")
		_, err := gatewayStatus(socket, false)
		kv("Desktop", "optional for the shared gateway")
		return 0, err
	}
	if mobileInstalled() {
		section("macOS · INCY for iPhone/iPad")
		kv("control", "incy-cli mobile tui | status | on | off | open")
		if _, err := cmdMobile([]string{"status"}); err != nil {
			kv("system VPN", err.Error())
		}
		if mobileDefault() {
			kv("Desktop", "optional for local proxy and Desktop server database")
			if bridge.ReadStatus() == nil {
				return 0, nil
			}
		}
	}
	section("paths")
	kv("data dir", p.DataDir)
	kv("prefs dir", p.PrefsDir)
	kv("db", existsMark(p.DBPath()))
	kv("prefs", existsMark(p.PrefsPath()))
	kv("core lib", coreLibMark(p))

	section("database")
	if db, err := openDB(); err != nil {
		kv("open", fmt.Sprint("FAIL: ", err))
	} else {
		servers, err1 := db.Servers()
		subs, err2 := db.Subscriptions()
		db.Close()
		if err1 != nil || err2 != nil {
			kv("read", "FAIL")
		} else {
			kv("servers", fmt.Sprint(len(servers)))
			kv("subscriptions", fmt.Sprint(len(subs)))
		}
	}

	section("preferences")
	if pr, err := loadPrefs(); err == nil {
		v := pr.View()
		kv("selectedServerId", v.SelectedServerID)
		kv("tunnelMode", v.TunnelMode)
		kv("socksPort", fmt.Sprint(v.SocksPort))
	} else {
		kv("read", "FAIL")
	}

	section("core")
	lib, err := bridge.LocateCore("")
	if err != nil {
		kv("locate", fmt.Sprint("not found: ", err))
	} else {
		kv("path", lib)
		if core, err := bridge.Open(lib); err != nil {
			kv("load", fmt.Sprint("FAIL: ", err))
		} else {
			ver, _ := core.Version()
			kv("version", ver)
			kv("running", fmt.Sprint(core.IsRunning()))
			core.Close()
		}
	}

	section("runtime")
	if st := bridge.ReadStatus(); st != nil {
		kv("daemon", fmt.Sprintf("running (pid %d, %s)", st.PID, st.ServerName))
	} else {
		kv("daemon", "off")
	}
	kv("port 10808", portMark(10808))
	kv("port 10809", portMark(10809))
	if runtime.GOOS == "windows" {
		kv("GUI TUN", fmt.Sprint(bridge.AdapterUp("tun_incy")))
		kv("CLI TUN routes", fmt.Sprint(bridge.TUNReady()))
		kv("CLI service", serviceMark("IncyCliTunnel"))
		kv("GUI service", serviceMark("IncyTunnel"))
	}

	section("deep links")
	kv("scheme", "incy:// (open/connect/disconnect/toggle/import/add)")
	return 0, nil
}

func mobileInstalled() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	home, _ := os.UserHomeDir()
	return hasMobileINCY("/Applications", filepath.Join(home, "Applications"))
}

func mobileDefault() bool {
	if !mobileInstalled() || os.Getenv("INCY_DATA_DIR") != "" || os.Getenv("INCY_CORE_DIR") != "" || os.Getenv("INCY_PREFS_DIR") != "" {
		return false
	}
	_, err := os.Stat(paths.Detect().DBPath())
	return os.IsNotExist(err)
}

func hasMobileINCY(dirs ...string) bool {
	for _, dir := range dirs {
		if info, err := os.Stat(filepath.Join(dir, "INCY.app", "Wrapper", "incy.app", "Info.plist")); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func section(name string) {
	fmt.Printf("\n== %s ==\n", name)
}

func kv(k, v string) {
	fmt.Printf("  %-18s %s\n", k+":", v)
}

func existsMark(path string) string {
	if _, err := os.Stat(path); err == nil {
		return "ok (" + path + ")"
	}
	return "MISSING (" + path + ")"
}

func coreLibMark(p paths.Paths) string {
	lib := p.CoreLibPath()
	if lib == "" {
		return "not found (no INCY installation detected)"
	}
	if _, err := os.Stat(lib); err == nil {
		return "ok (" + lib + ")"
	}
	return "MISSING (" + lib + ")"
}

func portMark(port int) string {
	if portListening(port) {
		return fmt.Sprintf("listening :%d", port)
	}
	return fmt.Sprintf("free :%d", port)
}

func serviceMark(name string) string {
	out, err := exec.Command("sc.exe", "query", name).Output()
	if err != nil {
		return "not installed or inaccessible"
	}
	if strings.Contains(string(out), "RUNNING") {
		return "RUNNING"
	}
	return "installed"
}

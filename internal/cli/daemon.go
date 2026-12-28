package cli

import (
	"flag"
	"fmt"
	"os"

	"incy-cli/internal/bridge"
)

// runDaemon is the hidden entrypoint: it owns the native core for the
// lifetime of the tunnel and serves control commands on localhost.
func runDaemon(args []string) (int, error) {
	fs := flag.NewFlagSet("__daemon", flag.ContinueOnError)
	tun := fs.Bool("tun", false, "use native Windows TUN")
	launch := fs.String("launch", "", "launch identifier")
	serverID := fs.String("server", "", "server id to run")
	socksPort := fs.Int("socks-port", 10808, "SOCKS5 inbound port")
	httpPort := fs.Int("http-port", 10809, "HTTP inbound port")
	corePath := fs.String("core", "", "path to incycore library")
	testURL := fs.String("test-url", "https://www.gstatic.com/generate_204", "ping/test URL")
	logLevel := fs.String("log-level", "warning", "core log level")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}

	if *tun {
		*corePath = ""
	}
	lib, err := bridge.LocateCore(*corePath)
	if err != nil {
		bridge.ReportStartError(*launch, err)
		fmt.Fprintln(os.Stderr, "daemon:", err)
		return 1, nil
	}

	err = bridge.DaemonMain(*serverID, bridge.Options{
		TUN: *tun, SocksPort: *socksPort,
		HTTPPort: *httpPort,
		LogLevel: *logLevel,
		LogPath:  bridge.LogPath(),
	}, lib, *testURL, *launch)
	if err != nil {
		bridge.ReportStartError(*launch, err)
		fmt.Fprintln(os.Stderr, "daemon:", err)
		return 1, nil
	}
	return 0, nil
}

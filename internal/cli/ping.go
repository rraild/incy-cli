package cli

import (
	"flag"
	"fmt"

	"incy-cli/internal/bridge"
	"incy-cli/internal/paths"
)

// cmdPing measures latency through the tunnel.
func cmdPing(args []string) (int, error) {
	fs := flag.NewFlagSet("ping", flag.ContinueOnError)
	timeout := fs.Int("timeout", 3, "timeout in seconds")
	fs.Parse(args)

	query := ""
	if fs.NArg() > 0 {
		query = fs.Arg(0)
	}
	srv, _, db, err := resolveServer(query)
	if err != nil {
		return 1, err
	}
	defer db.Close()

	testURL := "https://www.gstatic.com/generate_204"
	if p, err := loadPrefs(); err == nil {
		if u := p.View().PingTestURL; u != "" {
			testURL = u
		}
	}

	st := bridge.ReadStatus()
	if st != nil && st.Service {
		ms, err := bridge.PingThroughProxy(fmt.Sprintf("127.0.0.1:%d", st.HTTPPort), testURL, *timeout)
		if err != nil {
			return 1, err
		}
		fmt.Printf("%s  %dms (via service)\n", displayServerName(st.ServerName), ms)
		return 0, nil
	}
	if st != nil {
		resp, err := bridge.Send(st.Addr, st.Token, map[string]any{
			"cmd":     "ping",
			"token":   st.Token,
			"testURL": testURL,
			"timeout": *timeout,
		})
		if err != nil {
			return 1, err
		}
		if ok, _ := resp["ok"].(bool); !ok {
			e, _ := resp["error"].(string)
			return 1, fmt.Errorf("ping failed: %s", e)
		}
		ms, _ := resp["latencyMs"].(float64)
		// While the tunnel is up the ping samples through it, so a
		// query for a different server still measures the tunnel's.
		note := ""
		if st.ServerName != "" && st.ServerName != srv.Name {
			note = fmt.Sprintf("  (via tunnel: %s)", displayServerName(st.ServerName))
		}
		fmt.Printf("%s  %dms%s\n", displayServerName(srv.Name), int64(ms), note)
		return 0, nil
	}

	// No daemon: load the core in-process and probe the server directly
	// with its full config (the same probe the app uses for list latencies).
	lib, err := bridge.LocateCore("")
	if err != nil {
		return 1, err
	}
	core, err := bridge.Open(lib)
	if err != nil {
		return 1, err
	}
	defer core.Close()
	if geo := paths.Detect().GeoDir(); geo != "" {
		_ = core.SetAssetsPath(geo)
	}

	// Inbounds stripped: the GUI (or a running daemon) may own the
	// config's socks/http ports, and a second core binding them would
	// fail with WSAEADDRINUSE and report a flat 10000ms.
	ms, err := core.PingConfig(bridge.StripInbounds(srv.FullConfig), *timeout, testURL)
	if err != nil {
		return 1, fmt.Errorf("ping %s: %w", displayServerName(srv.Name), err)
	}
	fmt.Printf("%s  %dms\n", displayServerName(srv.Name), ms)
	return 0, nil
}

package cli

import (
	"flag"
	"fmt"
	"strings"

	"incy-cli/internal/bridge"
	"incy-cli/internal/paths"
)

func cmdOn(args []string) (int, error) {
	fs := flag.NewFlagSet("on", flag.ContinueOnError)
	proxy := fs.Bool("proxy", false, "local SOCKS5 + HTTP only")
	var opts bridge.SpawnOpts
	fs.IntVar(&opts.SocksPort, "socks-port", 0, "SOCKS5 port (0 = auto)")
	fs.IntVar(&opts.HTTPPort, "http-port", 0, "HTTP port (0 = auto)")
	fs.StringVar(&opts.CorePath, "core", "", "custom core (proxy mode only)")
	fs.StringVar(&opts.TestURL, "test-url", "https://www.gstatic.com/generate_204", "ping URL")
	fs.StringVar(&opts.LogLevel, "log-level", "warning", "core log level")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	if socket := defaultGateway(); socket != "" && fs.NFlag() == 0 && bridge.ReadStatus() == nil {
		return gatewayOn(socket, strings.Join(fs.Args(), " "))
	}
	opts.TUN = bridge.DefaultTUN && !*proxy
	if opts.TUN && opts.CorePath != "" {
		return 2, fmt.Errorf("--core requires --proxy")
	}
	session, err := beginSession()
	if err != nil {
		return 1, err
	}
	defer session.Close()
	srv, _, db, err := resolveServer(strings.Join(fs.Args(), " "))
	if err != nil {
		return 1, err
	}
	db.Close()
	opts.ServerID = srv.ID
	opts.ProfileKey = bridge.ProfileKey(srv.ID, srv.FullConfig)
	st, err := connect(opts)
	if err != nil {
		return 1, err
	}
	fmt.Printf("connected: %s (%s)\n", displayServerName(st.ServerName), st.Mode)
	fmt.Printf("  socks5:  127.0.0.1:%d\n  http:    127.0.0.1:%d\n", st.SocksPort, st.HTTPPort)
	fmt.Printf("  core:    %s (pid %d)\n", st.CoreVersion, st.PID)
	fmt.Println("  check:   incy-cli status --ip")
	return 0, nil
}

func connect(opts bridge.SpawnOpts) (*bridge.Status, error) {
	if opts.TUN && bridge.AdapterUp("tun_incy") {
		return nil, fmt.Errorf("INCY GUI TUN is active. Disconnect it in INCY first")
	}
	rp, err := bridge.LoadRouting(paths.Detect())
	if err != nil {
		return nil, err
	}
	if opts.TUN {
		opts.ProfileKey = rp.Key(opts.ProfileKey)
		if err := bridge.CheckProfile(opts.ProfileKey); err != nil {
			return nil, err
		}
	}
	lib, err := bridge.LocateCore(opts.CorePath)
	if err != nil {
		return nil, err
	}
	opts.CorePath = lib
	if opts.SocksPort < 0 || opts.SocksPort > 65535 || opts.HTTPPort < 0 || opts.HTTPPort > 65535 || opts.SocksPort != 0 && opts.SocksPort == opts.HTTPPort {
		return nil, fmt.Errorf("invalid proxy ports")
	}
	if st := bridge.ReadStatus(); st != nil {
		if st.ServerID == opts.ServerID && (st.Mode == "tun") == opts.TUN {
			if opts.TUN && !bridge.TUNReady() {
				return nil, fmt.Errorf("TUN routes missing; run incy-cli off and reconnect")
			}
			return st, nil
		}
		if err := bridge.Stop(st); err != nil {
			return nil, err
		}
	}
	sp, hp := bridge.PickPorts()
	if opts.SocksPort == 0 {
		opts.SocksPort = sp
	}
	if opts.HTTPPort == 0 {
		opts.HTTPPort = hp
	}
	return bridge.Spawn(opts)
}

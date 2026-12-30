package cli

import (
	"flag"
	"fmt"
	"time"

	"incy-cli/internal/bridge"
)

func cmdStatus(args []string) (int, error) {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	showIP := fs.Bool("ip", false, "check egress IP through the active connection")
	if err := fs.Parse(args); err != nil {
		return 2, nil
	}
	proxy := ""
	st := bridge.ReadStatus()
	socket := defaultGateway()
	switch {
	case st != nil:
		backend := "daemon"
		if st.Service {
			backend = "Windows service"
		}
		fmt.Printf("tunnel:   incy-cli %s\n  server:   %s\n  mode:     %s\n", backend, displayServerName(st.ServerName), st.Mode)
		if st.Mode == "tun" {
			if !bridge.TUNReady() {
				return 1, fmt.Errorf("TUN adapter or routes missing; disconnect and reconnect")
			}
			fmt.Printf("  adapter:  %s (IPv4 + IPv6 routes)\n", bridge.TUNName)
		} else {
			proxy = fmt.Sprintf("http://127.0.0.1:%d", st.HTTPPort)
		}
		fmt.Printf("  socks5:   127.0.0.1:%d\n  http:     127.0.0.1:%d\n", st.SocksPort, st.HTTPPort)
		fmt.Printf("  core:     %s\n  pid:      %d (since %s)\n", st.CoreVersion, st.PID, st.StartedAt)
	case socket != "":
		var err error
		proxy, err = gatewayStatus(socket, *showIP)
		if err != nil {
			return 1, err
		}
	case mobileDefault():
		if *showIP {
			return cmdMobile([]string{"status", "--ip"})
		}
		return cmdMobile([]string{"status"})
	case bridge.AdapterUp("tun_incy"):
		fmt.Println("tunnel:   INCY app (GUI)\n  adapter:  tun_incy\n  CLI:      off")
	default:
		fmt.Println("tunnel:   off (incy-cli)")
		return 0, nil
	}
	if *showIP {
		ip, err := bridge.PublicIP(proxy, 10*time.Second)
		if err != nil {
			return 1, fmt.Errorf("public IP: %w", err)
		}
		fmt.Printf("  public IP: %s\n", ip)
	}
	return 0, nil
}

package bridge

import (
	"fmt"
	"net"
	"runtime"
	"strings"
)

const TUNName = "incy-cli"
const DefaultTUN = runtime.GOOS == "windows"

func AdapterUp(name string) bool {
	iface, err := net.InterfaceByName(name)
	return err == nil && iface.Flags&net.FlagUp != 0
}

func CheckTUN() error {
	if !DefaultTUN {
		return fmt.Errorf("TUN requires Windows")
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return fmt.Errorf("check network adapters: %w", err)
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		switch strings.ToLower(iface.Name) {
		case "tun_incy":
			return fmt.Errorf("INCY GUI TUN is active. Disconnect it in INCY first")
		case TUNName:
			return fmt.Errorf("adapter %s is already active", TUNName)
		}
	}
	return nil
}

// configureTUN preserves the server's outbound and split-routing policy.
// Split defaults take priority over an existing physical /0. Xray binds
// its own outbound sockets to the physical uplink to avoid routing loops.
func configureTUN(cfg map[string]any) error {
	out, _ := cfg["outbounds"].([]any)
	if len(out) == 0 {
		return fmt.Errorf("TUN: missing outbounds")
	}
	const dnsTag = "incy-cli-dns"
	for _, v := range out {
		ob, _ := v.(map[string]any)
		if ob["tag"] == dnsTag {
			return fmt.Errorf("TUN: reserved outbound tag %s", dnsTag)
		}
	}
	in := map[string]any{
		"tag": "tun-in", "protocol": "tun",
		"settings": map[string]any{
			"name": TUNName, "mtu": 1500, "userLevel": 8,
			"gateway":                []string{"198.18.0.1/16", "fd19:1c7::1/64"},
			"dns":                    []string{"198.18.0.2"},
			"autoSystemRoutingTable": []string{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"},
			"autoOutboundsInterface": "auto",
			"autoSystemWfpBlockLeak": []string{"dns"},
		},
		"sniffing": map[string]any{"enabled": true, "destOverride": []string{"http", "tls", "quic"}, "routeOnly": true},
	}
	list, _ := cfg["inbounds"].([]any)
	cfg["inbounds"] = append(list, in)
	// Send the adapter's virtual resolver to the profile's DNS module
	// before private-address rules can send it back into the adapter.
	if dns, _ := cfg["dns"].(map[string]any); dns == nil || dns["servers"] == nil {
		cfg["dns"] = map[string]any{"servers": []string{"1.1.1.1", "8.8.8.8"}}
	}
	cfg["outbounds"] = append(out, map[string]any{"tag": dnsTag, "protocol": "dns", "settings": map[string]any{"nonIPQuery": "skip"}})
	routing, _ := cfg["routing"].(map[string]any)
	if routing == nil {
		routing = map[string]any{}
		cfg["routing"] = routing
	}
	rules, _ := routing["rules"].([]any)
	dnsRule := map[string]any{"type": "field", "inboundTag": []string{"tun-in"}, "ip": []string{"198.18.0.2/32"}, "port": "53", "outboundTag": dnsTag}
	routing["rules"] = append([]any{dnsRule}, rules...)
	return nil
}

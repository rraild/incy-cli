package bridge

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"time"

	"incy-cli/internal/paths"
)

var hostPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9.-]{0,253}$")

// ProbeRoute tests the domain/IP as supplied, without resolving it. Every
// exit is redirected to a separate loopback listener. No server secrets,
// subscription transports, system routes or public DNS servers are used.
func (r *RoutingProfile) ProbeRoute(p paths.Paths, host string) (string, error) {
	if !r.HasProfile() {
		return "", fmt.Errorf("select a downloaded routing profile in INCY first")
	}
	if !hostPattern.MatchString(host) {
		return "", fmt.Errorf("expected a domain (ASCII or punycode) or IPv4 address")
	}
	geo, err := r.GeoDir(p)
	if err != nil {
		return "", err
	}
	// A domain probe should not depend on whether incy-cli itself is excluded.
	policy := *r
	policy.processes = nil
	return policy.probe(geo, host)
}

func (r *RoutingProfile) probe(geo, host string) (string, error) {
	raw, err := r.Apply(probeConfig)
	if err != nil {
		return "", err
	}
	var cfg map[string]any
	if err = json.Unmarshal([]byte(raw), &cfg); err != nil {
		return "", err
	}
	delete(cfg, "dns")
	cfg["routing"].(map[string]any)["domainStrategy"] = "AsIs"
	cfg["log"] = map[string]any{"loglevel": "none"}
	result := make(chan string, 3)
	for _, v := range cfg["outbounds"].([]any) {
		out := v.(map[string]any)
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		defer ln.Close()
		go func(tag string) {
			if c, err := ln.Accept(); err == nil {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(3 * time.Second))
				req, err := http.ReadRequest(bufio.NewReader(c))
				if err != nil {
					return
				}
				req.Body.Close()
				if _, err := io.WriteString(c, "HTTP/1.1 204 No Content\r\nConnection: close\r\n\r\n"); err != nil {
					return
				}
				result <- tag
			}
		}(out["tag"].(string))
		out["protocol"] = "freedom"
		out["settings"] = map[string]any{"redirect": ln.Addr().String()}
	}
	lib, err := LocateCore("")
	if err != nil {
		return "", err
	}
	core, err := Open(lib)
	if err != nil {
		return "", err
	}
	defer core.Close()
	if err = core.SetAssetsPath(geo); err != nil {
		return "", err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := ln.Addr().(*net.TCPAddr)
	ln.Close()
	cfg["inbounds"] = []any{map[string]any{"tag": "probe", "protocol": "http", "port": addr.Port, "listen": "127.0.0.1"}}
	b, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	if err = core.Start(string(b)); err != nil {
		return "", err
	}
	defer core.Stop()
	c, err := net.DialTimeout("tcp4", addr.String(), 2*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err = fmt.Fprintf(c, "GET http://%s/ HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", host, host); err != nil {
		return "", err
	}
	// Finish the entire loopback exchange before stopping the core. Stopping
	// immediately on Accept can race the Linux runtime's forwarding tasks.
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return "", fmt.Errorf("route probe response: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return "", fmt.Errorf("route probe HTTP status %d", resp.StatusCode)
	}
	select {
	case tag := <-result:
		return tag, nil
	case <-time.After(3 * time.Second):
		return "", fmt.Errorf("route probe timed out")
	}
}

const probeConfig = `{"outbounds":[
 {"tag":"direct","protocol":"freedom"},
 {"tag":"block","protocol":"blackhole"},
 {"tag":"proxy","protocol":"vless"}
]}`

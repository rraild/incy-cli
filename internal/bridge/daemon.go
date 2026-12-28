package bridge

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
)

// Status is the daemon's state, persisted to StateDir/daemon.json.
type Status struct {
	Service     bool   `json:"-"`
	Launch      string `json:"launch,omitempty"`
	PID         int    `json:"pid"`
	Addr        string `json:"addr"`
	Token       string `json:"token"`
	StartedAt   string `json:"startedAt"`
	ServerID    string `json:"serverId"`
	ServerName  string `json:"serverName"`
	Mode        string `json:"mode"`
	SocksPort   int    `json:"socksPort"`
	HTTPPort    int    `json:"httpPort"`
	CoreVersion string `json:"coreVersion"`
}

// StateDir returns the CLI state directory, creating it when needed.
func StateDir() (string, error) {
	p := paths.Detect()
	if err := os.MkdirAll(p.StateDir, 0o755); err != nil {
		return "", err
	}
	return p.StateDir, nil
}

func statusFilePath() string {
	p := paths.Detect()
	return filepath.Join(p.StateDir, "daemon.json")
}

func logFilePath() string {
	p := paths.Detect()
	return filepath.Join(p.StateDir, "daemon.log")
}

// LogPath returns the daemon/core log file path.
func LogPath() string { return logFilePath() }

// ReadStatus returns the daemon status if the daemon is alive.
// A stale file (dead pid / unreachable port) is removed and reported as nil.
func ReadStatus() *Status {
	if st := serviceStatus(); st != nil {
		return st
	}
	data, err := os.ReadFile(statusFilePath())
	if err != nil {
		return nil
	}
	var st Status
	if err := json.Unmarshal(data, &st); err != nil {
		return nil
	}
	conn, err := net.DialTimeout("tcp", st.Addr, 500*time.Millisecond)
	if err != nil {
		_ = os.Remove(statusFilePath())
		return nil
	}
	conn.Close()
	return &st
}

// Send issues one control command to the daemon.
func Send(addr, token string, req any) (map[string]any, error) {
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	b, _ := json.Marshal(req)
	b = append(b, '\n')
	if _, err := conn.Write(b); err != nil {
		return nil, err
	}
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return nil, err
	}
	var resp map[string]any
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// PickPorts chooses inbound ports: the app's defaults when free,
// otherwise the 20808/20809 pair so CLI and GUI never collide.
func PickPorts() (socks, httpPort int) {
	socks, httpPort = 10808, 10809
	if portInUse(socks) || portInUse(httpPort) {
		socks, httpPort = 20808, 20809
	}
	return
}

func portInUse(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// PortInUse reports whether something listens on 127.0.0.1:port.
func PortInUse(port int) bool { return portInUse(port) }

// SpawnOpts configures a daemon launch.
type SpawnOpts struct {
	ProfileKey string
	TUN        bool
	ServerID   string
	SocksPort  int
	HTTPPort   int
	CorePath   string
	TestURL    string
	LogLevel   string
}

// Spawn launches the detached daemon process and waits for it to report
// ready (max 20s). Returns the live status.
func Spawn(opts SpawnOpts) (*Status, error) {
	if opts.TUN {
		if err := CheckTUN(); err != nil {
			return nil, err
		}
		if st, err := startService(opts); err != nil || st != nil {
			return st, err
		}
	}
	launch := rand.Text()
	defer os.Remove(startErrorPath(launch))
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if _, err := StateDir(); err != nil {
		return nil, err
	}
	logPath := logFilePath()
	logF, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer logF.Close()

	args := []string{"__daemon", "--launch", launch,
		"--server", opts.ServerID,
		"--socks-port", fmt.Sprint(opts.SocksPort),
		"--http-port", fmt.Sprint(opts.HTTPPort),
		"--test-url", opts.TestURL,
		"--log-level", opts.LogLevel,
	}
	elevated := false
	if opts.TUN {
		args = append(args, "--tun")
		elevated, err = elevateDaemon(exe, args)
		if err != nil {
			return nil, err
		}
	} else if opts.CorePath != "" {
		args = append(args, "--core", opts.CorePath)
	}

	if !elevated {
		cmd := exec.Command(exe, args...)
		cmd.Stdout = logF
		cmd.Stderr = logF
		cmd.Stdin = nil
		cmd.SysProcAttr = detachedAttrs()
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("spawn daemon: %w", err)
		}
		_ = cmd.Process.Release()
	}

	// Wait for the status file.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(startErrorPath(launch)); err == nil && len(data) > 0 {
			return nil, errors.New(string(data))
		}
		if st := ReadStatus(); st != nil && st.Launch == launch {
			return st, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil, fmt.Errorf("daemon startup timed out; see %s", logPath)
}

func startErrorPath(launch string) string {
	return filepath.Join(paths.Detect().StateDir, "start-"+launch+".err")
}

func ReportStartError(launch string, err error) {
	if len(launch) == 26 && strings.IndexFunc(launch, func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7') }) == -1 {
		_ = os.WriteFile(startErrorPath(launch), []byte(err.Error()), 0600)
	}
}

func Stop(st *Status) error {
	if st.Service {
		return stopService(st)
	}
	reply, err := Send(st.Addr, st.Token, map[string]any{"cmd": "stop", "token": st.Token})
	if err != nil {
		return fmt.Errorf("stop daemon: %w", err)
	}
	if reply["ok"] != true {
		return fmt.Errorf("stop daemon: %v", reply["error"])
	}
	for range 100 {
		current := ReadStatus()
		if current == nil || current.Token != st.Token {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("daemon did not confirm shutdown")
}

// DaemonMain runs the daemon loop until stopped.
func DaemonMain(serverID string, opts Options, corePath, testURL, launch string) error {
	release, err := lockDaemon()
	if err != nil {
		return err
	}
	defer release()
	if opts.TUN {
		if err := prepareTUN(corePath); err != nil {
			return err
		}
	}
	p := paths.Detect()

	db, err := incydb.Open(p.DBPath())
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	servers, err := db.Servers()
	db.Close()
	if err != nil {
		return fmt.Errorf("read servers: %w", err)
	}
	var target *incydb.Server
	for i := range servers {
		if servers[i].ID == serverID {
			target = &servers[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("server %s not found in INCY database", serverID)
	}

	rp, err := LoadRouting(p)
	if err != nil {
		return err
	}
	geo, err := rp.GeoDir(p)
	if err != nil {
		return err
	}
	raw, err := rp.Apply(target.FullConfig)
	if err != nil {
		return err
	}
	cfgJSON, err := BuildConfig(raw, MinimalServer{
		Name:     target.Name,
		Address:  target.Address,
		Port:     target.Port,
		Network:  target.Network,
		Security: target.Security,
		Protocol: target.Protocol,
	}, opts)
	if err != nil {
		return fmt.Errorf("build config: %w", err)
	}

	core, err := Open(corePath)
	if err != nil {
		return fmt.Errorf("open core: %w", err)
	}
	defer core.Close()

	coreVersion, _ := core.Version()
	if geo != "" {
		if err := core.SetAssetsPath(geo); err != nil {
			return err
		}
	}

	if err := core.Start(cfgJSON); err != nil {
		return fmt.Errorf("start core: %w", err)
	}
	stopCore := sync.OnceFunc(func() { _ = core.Stop() })
	defer stopCore()
	mode := "proxy"
	if opts.TUN {
		mode = "tun"
		if err := waitTUN(); err != nil {
			return err
		}
	}

	// Control listener.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	tokenBytes := make([]byte, 16)
	_, _ = rand.Read(tokenBytes)
	token := hex.EncodeToString(tokenBytes)

	st := &Status{
		Launch:      launch,
		PID:         os.Getpid(),
		Addr:        ln.Addr().String(),
		Token:       token,
		StartedAt:   time.Now().Format(time.RFC3339),
		ServerID:    target.ID,
		ServerName:  target.Name,
		Mode:        mode,
		SocksPort:   opts.SocksPort,
		HTTPPort:    opts.HTTPPort,
		CoreVersion: coreVersion,
	}
	if err := writeStatus(*st); err != nil {
		return err
	}

	defer os.Remove(statusFilePath())
	shutdown := sync.OnceFunc(func() {
		stopCore()
		_ = ln.Close()
	})

	// Stop signal handling.
	sigCh := make(chan os.Signal, 1)
	signalNotify(sigCh)
	go func() {
		<-sigCh
		shutdown()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			continue
		}
		go func(conn net.Conn) {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
			br := bufio.NewReader(conn)
			line, err := br.ReadBytes('\n')
			if err != nil && len(line) == 0 {
				return
			}
			var req map[string]any
			if err := json.Unmarshal(line, &req); err != nil {
				return
			}
			resp := handleCommand(req, core, st, shutdown, testURL, cfgJSON)
			out, _ := json.Marshal(resp)
			_, _ = conn.Write(append(out, '\n'))
		}(conn)
	}
}

func handleCommand(req map[string]any, core Core,
	st *Status, shutdown func(), testURL, cfgJSON string,
) map[string]any {
	cmd, _ := req["cmd"].(string)
	tok, _ := req["token"].(string)
	if tok != st.Token {
		return map[string]any{"ok": false, "error": "bad token"}
	}
	switch cmd {
	case "status":
		return map[string]any{"ok": true, "running": core.IsRunning(), "status": st}
	case "ping":
		urlStr := testURL
		if u, ok := req["testURL"].(string); ok && u != "" {
			urlStr = u
		}
		timeout := 3
		if t, ok := req["timeout"].(float64); ok && t > 0 {
			timeout = int(t)
		}
		if core.IsRunning() {
			// The core's PingConfig spins up a second instance and
			// refuses while one is running (flat 10000ms), so sample
			// through the daemon's own HTTP proxy instead.
			ms, err := PingThroughProxy(
				fmt.Sprintf("127.0.0.1:%d", st.HTTPPort), urlStr, timeout)
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error()}
			}
			return map[string]any{"ok": true, "latencyMs": ms}
		}
		// Same probe the app uses for list latencies: run the server's
		// config through the core's PingConfig. Inbounds are stripped —
		// the probe core must not fight the running one for ports.
		ms, err := core.PingConfig(StripInbounds(cfgJSON), timeout, urlStr)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}
		}
		return map[string]any{"ok": true, "latencyMs": ms}
	case "stop":
		go func() {
			time.Sleep(50 * time.Millisecond)
			shutdown()
		}()
		return map[string]any{"ok": true}
	}
	return map[string]any{"ok": false, "error": "unknown command: " + cmd}
}

func writeStatus(st Status) error {
	b, _ := json.MarshalIndent(st, "", "  ")
	return os.WriteFile(statusFilePath(), b, 0o600)
}

// PingThroughProxy measures latency by fetching testURL through the
// daemon's own HTTP proxy — an end-to-end sample while the tunnel is up.
// The core's PingConfig can't help then: it refuses to start a second
// instance while one is running (flat 10000ms, "single-instance core").
func PingThroughProxy(proxyAddr, testURL string, timeoutSec int) (int64, error) {
	u, err := url.Parse("http://" + proxyAddr)
	if err != nil {
		return 0, err
	}
	tr := &http.Transport{
		Proxy:               http.ProxyURL(u),
		DisableCompression:  true,
		DisableKeepAlives:   true,
		MaxIdleConns:        1,
		MaxIdleConnsPerHost: 1,
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   time.Duration(timeoutSec) * time.Second,
	}

	start := time.Now()
	resp, err := client.Get(testURL)
	elapsed := time.Since(start)
	if err != nil {
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("ping %s: HTTP %d", testURL, resp.StatusCode)
	}
	return elapsed.Milliseconds(), nil
}

// PublicIP fetches the public IP, optionally through an HTTP proxy.
// Uses httpbin.org because the routing profiles may send api.ipify.org's
// address to the direct outbound (it lands in the custom geoip:direct
// list), which would report the local IP even through the tunnel.
func PublicIP(proxyURL string, timeout time.Duration) (string, error) {
	tr := &http.Transport{}
	if proxyURL != "" {
		if u, err := url.Parse(proxyURL); err == nil {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	client := &http.Client{Transport: tr, Timeout: timeout}

	resp, err := client.Get("https://httpbin.org/ip")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Origin string `json:"origin"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 512)).Decode(&out) != nil {
		return "", fmt.Errorf("IP lookup failed (%s)", resp.Status)
	}
	ip := strings.TrimSpace(strings.Split(out.Origin, ",")[0])
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("invalid IP lookup response")
	}
	return ip, nil
}

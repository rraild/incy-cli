package bridge

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"incy-cli/internal/incydb"
	"incy-cli/internal/paths"
)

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

	target, err := daemonServer(p.DBPath(), serverID)
	if err != nil {
		return err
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

	st := &Status{
		Launch:      launch,
		PID:         os.Getpid(),
		StartedAt:   time.Now().Format(time.RFC3339),
		ServerID:    target.ID,
		ServerName:  target.Name,
		Mode:        mode,
		SocksPort:   opts.SocksPort,
		HTTPPort:    opts.HTTPPort,
		CoreVersion: coreVersion,
	}
	return serveDaemon(st, core, stopCore, testURL, cfgJSON)
}

func daemonServer(path, id string) (*incydb.Server, error) {
	db, err := incydb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	servers, err := db.Servers()
	db.Close()
	if err != nil {
		return nil, fmt.Errorf("read servers: %w", err)
	}
	for i := range servers {
		if servers[i].ID == id {
			return &servers[i], nil
		}
	}
	return nil, fmt.Errorf("server %s not found in INCY database", id)
}

func serveDaemon(st *Status, core Core, stopCore func(), testURL, cfgJSON string) error {
	// Control listener.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	tokenBytes := make([]byte, 16)
	_, _ = rand.Read(tokenBytes)
	st.Addr = ln.Addr().String()
	st.Token = hex.EncodeToString(tokenBytes)
	if err := writeStatus(*st); err != nil {
		return err
	}

	defer func() {
		// A concurrent status reader can briefly prevent deletion on Windows.
		// Keep the daemon lock until cleanup finishes.
		for range 10 {
			if err := os.Remove(statusFilePath()); err == nil || os.IsNotExist(err) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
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

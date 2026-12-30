package bridge

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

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
	if err := os.MkdirAll(p.StateDir, 0o700); err != nil {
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
// A stale file with a refused connection is removed and reported as nil.
func ReadStatus() *Status {
	if st := serviceStatus(); st != nil {
		return st
	}
	st, _ := daemonStatus()
	return st
}

func daemonStatus() (*Status, error) {
	st, err := readDaemonFile()
	if err != nil || st == nil {
		return nil, err
	}
	conn, err := net.DialTimeout("tcp", st.Addr, 500*time.Millisecond)
	if err != nil {
		if !errors.Is(err, connectionRefused) {
			return nil, err
		}
		_ = os.Remove(statusFilePath())
		return nil, nil
	}
	conn.Close()
	return st, nil
}

func readDaemonFile() (*Status, error) {
	data, err := os.ReadFile(statusFilePath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st Status
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("invalid daemon status: %w", err)
	}
	host, _, err := net.SplitHostPort(st.Addr)
	if err != nil || host != "127.0.0.1" || st.Token == "" {
		return nil, errors.New("invalid daemon control endpoint")
	}
	return &st, nil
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
	logF, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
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

// StopAll also checks for a separate proxy hidden by the service in ReadStatus.
func StopAll() error {
	return errors.Join(stopCLIService(), stopDaemon())
}

func stopDaemon() error {
	st, err := daemonStatus()
	if err != nil || st == nil {
		return err
	}
	return Stop(st)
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
		// Give the daemon time to remove the file before opening it again.
		// On Windows an open reader can prevent deletion.
		time.Sleep(100 * time.Millisecond)
		current, err := readDaemonFile()
		if err != nil {
			return fmt.Errorf("confirm daemon shutdown: %w", err)
		}
		if current == nil || current.Token != st.Token {
			return nil
		}
	}
	return fmt.Errorf("daemon did not confirm shutdown")
}

func writeStatus(st Status) error {
	b, _ := json.MarshalIndent(st, "", "  ")
	return os.WriteFile(statusFilePath(), b, 0o600)
}

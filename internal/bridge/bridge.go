// Package bridge drives the native INCY core (incycore.dll /
// libincycore.dylib / libincycore.so) — the same xray-based engine the
// GUI app uses — so a tunnel can be started, stopped and queried from
// the CLI.
//
// On Windows the core is a plain PE DLL loaded through syscall.LazyDLL.
// On macOS/Linux it is loaded with dlopen/dlsym through purego.
package bridge

import (
	"errors"
	"fmt"

	"incy-cli/internal/paths"
)

// Core is the control plane over the native library.
type Core interface {
	// Version returns the core's version string.
	Version() (string, error)
	// SetAssetsPath points the core at the geo assets directory
	// (geoip.dat / geosite.dat).
	SetAssetsPath(dir string) error
	// Start launches the engine with a full xray config JSON.
	Start(configJSON string) error
	// Stop shuts the engine down.
	Stop() error
	// IsRunning reports whether the engine is up.
	IsRunning() bool
	// Ping measures latency through a proxy. proxyAddr is host:port of
	// a SOCKS/HTTP proxy, testURL the probe URL, timeout in seconds.
	// Returns milliseconds; the error is non-nil when unreachable.
	Ping(proxyAddr, testURL string, timeoutSec int) (int64, error)
	// PingConfig measures latency by running a server's full xray config
	// directly (the same probe the app uses for list latencies).
	PingConfig(configJSON string, timeoutSec int, testURL string) (int64, error)
	// Close releases client resources. The Go shared runtime stays loaded.
	Close() error
}

// INCY uses 10000 as a sentinel even when it also returns an error string.
// That string can contain the entire test URL, including its query.
func pingResult(ms int64, msg string) (int64, error) {
	if ms > 0 && ms != 10000 {
		return ms, nil
	}
	if ms == 10000 || msg == "" {
		msg = "ping failed (no latency reported)"
	}
	return 0, errors.New(msg)
}

// Options tune how a config is prepared for the CLI.
type Options struct {
	TUN bool
	// SocksPort and HTTPPort are the inbound ports to expose.
	SocksPort int
	HTTPPort  int
	// LogLevel is the xray log level ("none", "warning", ...).
	LogLevel string
	// LogPath receives xray error logs.
	LogPath string
}

// Open loads the native core from the given library path.
func Open(libPath string) (Core, error) {
	return openCore(libPath)
}

// LocateCore finds the native core library, preferring the one shipped
// with the INCY installation. An override path (flag) wins when given.
func LocateCore(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	p := paths.Detect()
	lib := p.CoreLibPath()
	if lib != "" {
		if _, err := statFile(lib); err == nil {
			return lib, nil
		}
	}
	return "", fmt.Errorf("incycore library not found (set --core or reinstall INCY)")
}

//go:build linux || darwin

package bridge

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// C int is 32 bits on both amd64 and arm64. Keep char* results as
// pointers until their contents have been copied and freed.
type unixCore struct {
	version    func() *byte
	assets     func(string)
	start      func(string) *byte
	stop       func() *byte
	running    func() int32
	ping       func(int32, string, string, *int64) *byte
	pingConfig func(string, int32, string, string, *int64) *byte
	free       func(*byte)
}

// A Go c-shared library has its own runtime and background threads. Keep
// it mapped for the process lifetime, including between TUI ping batches.
var loadedCore struct {
	sync.Mutex
	path   string
	handle uintptr
	core   *unixCore
}

// Caller holds loadedCore.Mutex.
func loadLibrary(path string) (uintptr, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	if loadedCore.handle != 0 {
		if abs != loadedCore.path {
			return 0, errors.New("another INCY core is already loaded")
		}
		return loadedCore.handle, nil
	}
	h, err := purego.Dlopen(abs, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 0, fmt.Errorf("load %s: %w", abs, err)
	}
	loadedCore.path, loadedCore.handle = abs, h
	return h, nil
}

func openCore(path string) (Core, error) {
	loadedCore.Lock()
	defer loadedCore.Unlock()
	h, err := loadLibrary(path)
	if err != nil {
		return nil, err
	}
	if loadedCore.core != nil {
		return loadedCore.core, nil
	}
	c := new(unixCore)
	var initMemory func()
	for _, export := range []struct {
		name string
		dst  any
	}{
		{"IncycoreInitMemory", &initMemory},
		{"IncycoreFreeString", &c.free},
		{"IncycoreVersion", &c.version},
		{"IncycoreSetAssetsPath", &c.assets},
		{"IncycoreXrayStart", &c.start},
		{"IncycoreXrayStop", &c.stop},
		{"IncycoreXrayIsRunning", &c.running},
		{"IncycorePingProxy", &c.ping},
		{"IncycorePingConfig", &c.pingConfig},
	} {
		addr, err := purego.Dlsym(h, export.name)
		if err != nil {
			return nil, fmt.Errorf("incycore export %s: %w", export.name, err)
		}
		purego.RegisterFunc(export.dst, addr)
	}
	initMemory()
	loadedCore.core = c
	return c, nil
}

func (c *unixCore) readString(ptr *byte) string {
	if ptr == nil {
		return ""
	}
	defer c.free(ptr)
	return unix.BytePtrToString(ptr)
}

func (c *unixCore) Version() (string, error) {
	p := c.version()
	if p == nil {
		return "", errors.New("IncycoreVersion returned NULL")
	}
	return c.readString(p), nil
}

func (c *unixCore) SetAssetsPath(dir string) error {
	c.assets(dir)
	return nil
}
func (c *unixCore) IsRunning() bool { return c.running() != 0 }
func (c *unixCore) Close() error    { return nil }

func (c *unixCore) Start(cfg string) error {
	msg := c.readString(c.start(cfg))
	if c.IsRunning() {
		return nil
	}
	if msg == "" {
		msg = "not running"
	}
	return fmt.Errorf("xray start: %s", msg)
}

func (c *unixCore) Stop() error {
	msg := c.readString(c.stop())
	if !c.IsRunning() {
		return nil
	}
	if msg == "" {
		msg = "still running"
	}
	return fmt.Errorf("xray stop: %s", msg)
}

func (c *unixCore) Ping(addr, url string, timeout int) (int64, error) {
	var ms int64
	msg := c.readString(c.ping(int32(timeout), addr, url, &ms))
	return pingResult(ms, msg)
}

func (c *unixCore) PingConfig(cfg string, timeout int, url string) (int64, error) {
	var ms int64
	msg := c.readString(c.pingConfig(cfg, int32(timeout), url, "", &ms))
	return pingResult(ms, msg)
}

func pingResult(ms int64, msg string) (int64, error) {
	if ms > 0 {
		return ms, nil
	}
	if msg == "" {
		msg = "ping failed (no latency reported)"
	}
	return 0, errors.New(msg)
}

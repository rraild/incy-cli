//go:build windows

package bridge

import (
	"bytes"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// winCore loads incycore.dll and maps its exported C API.
//
// Signatures recovered from the app's JNA bindings (IncycoreLib.class):
//
//	char* IncycoreVersion(void)                        -> free with IncycoreFreeString
//	void  IncycoreSetAssetsPath(const char* dir)
//	char* IncycoreXrayStart(const char* cfgJSON)       -> NULL ok / msg
//	char* IncycoreXrayStop(void)                       -> NULL ok / msg
//	int   IncycoreXrayIsRunning(void)
//	char* IncycoreXrayQueryStats(int)
//	void  IncycoreFreeString(char*)
//	char* IncycorePingProxy(int timeoutSec,
//	                      const char* proxyAddr,
//	                      const char* testURL,
//	                      long long* outMs)             -> NULL ok / msg
//
// Procs are resolved at call time (not cached): the core's Go runtime is
// fragile around cached Proc state across calls, and FindProc is a cheap
// cached lookup anyway.
type winCore struct {
	path string
	dll  *syscall.DLL
}

func openCore(libPath string) (Core, error) {
	dll, err := syscall.LoadDLL(libPath)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", libPath, err)
	}
	c := &winCore{path: libPath, dll: dll}

	// The core is a Go c-shared library; its runtime spawns background
	// goroutines (observatory pings and friends). InitMemory puts its
	// allocator/state in order before anything else is called, exactly
	// like the GUI app does at startup.
	if p, err := dll.FindProc("IncycoreInitMemory"); err == nil {
		p.Call()
	}
	return c, nil
}

// proc resolves one export by name.
func (c *winCore) proc(name string) (*syscall.Proc, error) {
	p, err := c.dll.FindProc(name)
	if err != nil {
		return nil, fmt.Errorf("incycore export %s: %w", name, err)
	}
	return p, nil
}

// readString copies and (optionally) frees a returned char*.
func (c *winCore) readString(ptr uintptr) string {
	s := cString(ptr)
	if ptr != 0 {
		if fp, err := c.proc("IncycoreFreeString"); err == nil {
			fp.Call(ptr)
		}
	}
	return s
}

func (c *winCore) Version() (string, error) {
	p, err := c.proc("IncycoreVersion")
	if err != nil {
		return "", err
	}
	r, _, _ := p.Call()
	if r == 0 {
		return "", fmt.Errorf("IncycoreVersion returned NULL")
	}
	return c.readString(r), nil
}

func (c *winCore) SetAssetsPath(dir string) error {
	p, err := c.proc("IncycoreSetAssetsPath")
	if err != nil {
		return err
	}
	p.Call(uintptr(unsafe.Pointer(syscall.StringBytePtr(dir))))
	return nil
}

func (c *winCore) Start(configJSON string) error {
	p, err := c.proc("IncycoreXrayStart")
	if err != nil {
		return err
	}
	r, _, _ := p.Call(uintptr(unsafe.Pointer(syscall.StringBytePtr(configJSON))))
	msg := c.readString(r)
	if c.isRunning() != 0 {
		return nil
	}
	if msg != "" {
		return fmt.Errorf("xray start: %s", msg)
	}
	return fmt.Errorf("xray start failed (not running)")
}

func (c *winCore) Stop() error {
	p, err := c.proc("IncycoreXrayStop")
	if err != nil {
		return err
	}
	r, _, _ := p.Call()
	msg := c.readString(r)
	if c.isRunning() != 0 || msg == "" {
		return nil
	}
	return fmt.Errorf("xray stop: %s", msg)
}

func (c *winCore) IsRunning() bool {
	return c.isRunning() != 0
}

func (c *winCore) isRunning() int {
	p, err := c.proc("IncycoreXrayIsRunning")
	if err != nil {
		return 0
	}
	r, _, _ := p.Call()
	return int(r)
}

func (c *winCore) Ping(proxyAddr, testURL string, timeoutSec int) (int64, error) {
	p, err := c.proc("IncycorePingProxy")
	if err != nil {
		return 0, err
	}
	var ms int64
	r, _, _ := p.Call(uintptr(timeoutSec), uintptr(unsafe.Pointer(syscall.StringBytePtr(proxyAddr))), uintptr(unsafe.Pointer(syscall.StringBytePtr(testURL))),
		uintptr(unsafe.Pointer(&ms)))
	msg := c.readString(r)
	if ms > 0 {
		return ms, nil
	}
	if msg != "" {
		return 0, fmt.Errorf("%s", msg)
	}
	return 0, fmt.Errorf("ping failed (no latency reported)")
}

// PingConfig runs a server config through the core's own probe
// (IncycorePingConfig(config, timeout, testURL, proxyAddr, &ms)).
func (c *winCore) PingConfig(configJSON string, timeoutSec int, testURL string) (int64, error) {
	p, err := c.proc("IncycorePingConfig")
	if err != nil {
		return 0, err
	}
	var ms int64
	r, _, _ := p.Call(uintptr(unsafe.Pointer(syscall.StringBytePtr(configJSON))), uintptr(timeoutSec), uintptr(unsafe.Pointer(syscall.StringBytePtr(testURL))),
		0, uintptr(unsafe.Pointer(&ms)))
	msg := c.readString(r)
	if ms > 0 {
		return ms, nil
	}
	if msg != "" {
		return 0, fmt.Errorf("%s", msg)
	}
	return 0, fmt.Errorf("ping failed (no latency reported)")
}

func (c *winCore) Close() error {
	// syscall.DLL has no Release (that is a LazyDLL method); the process
	// exit reclaims everything.
	return nil
}

// RawCall loads the library and performs a single raw export call —
// a diagnostic for pinning down which export (or the first call itself)
// misbehaves. Arguments: string → char*, int → integer, *int64 → pointer.
// Returns the first return register (for char*-returning exports).
func RawCall(libPath, name string, args ...any) (uintptr, error) {
	dll, err := syscall.LoadDLL(libPath)
	if err != nil {
		return 0, err
	}
	p, err := dll.FindProc(name)
	if err != nil {
		return 0, err
	}
	var strings []*byte
	callArgs := make([]uintptr, 0, len(args))
	for _, a := range args {
		switch v := a.(type) {
		case string:
			b := syscall.StringBytePtr(v)
			strings = append(strings, b)
			callArgs = append(callArgs, uintptr(unsafe.Pointer(b)))
		case int:
			callArgs = append(callArgs, uintptr(v))
		case *int64:
			callArgs = append(callArgs, uintptr(unsafe.Pointer(v)))
		}
	}
	r1, _, _ := p.Call(callArgs...)
	runtime.KeepAlive(strings)
	runtime.KeepAlive(args)
	return r1, nil
}

// RawString reads a NUL-terminated C string returned by a raw call.
func RawString(ptr uintptr) string { return cString(ptr) }

// cString copies a NUL-terminated C string from the DLL's heap.
// ReadProcessMemory (current-process pseudo-handle) is used instead of a
// raw pointer dereference: the memory is C-allocated, and the syscall
// read keeps the uintptr→pointer dance vet-clean.
func cString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	buf := make([]byte, 4096)
	if !readProcMem(buf, ptr) {
		return ""
	}
	if n := bytes.IndexByte(buf, 0); n >= 0 {
		buf = buf[:n]
	}
	return string(buf)
}

var (
	k32Once sync.Once
	k32RPM  *syscall.Proc
)

// readProcMem copies len(dst) bytes from a same-process address.
func readProcMem(dst []byte, src uintptr) bool {
	k32Once.Do(func() {
		dll, err := syscall.LoadDLL("kernel32.dll")
		if err != nil {
			return
		}
		p, err := dll.FindProc("ReadProcessMemory")
		if err != nil {
			return
		}
		k32RPM = p
	})
	if k32RPM == nil {
		return false
	}
	r1, _, _ := k32RPM.Call(
		uintptr(^uintptr(0)), // (HANDLE)-1: current process
		src,
		uintptr(unsafe.Pointer(&dst[0])),
		uintptr(len(dst)),
	)
	return r1 != 0
}

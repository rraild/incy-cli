//go:build !windows

package bridge

/*
#include <dlfcn.h>
#include <stdlib.h>

// Native incycore API (same exports as incycore.dll; signatures recovered
// from the app's JNA bindings).
typedef struct {
    void* handle;
    void  (*initMemory)(void);
    char* (*version)(void);
    void  (*setAssets)(const char*);
    char* (*xrayStart)(const char*);
    char* (*xrayStop)(void);
    int   (*xrayRunning)(void);
    char* (*pingProxy)(int, const char*, const char*, long long*);
    char* (*pingConfig)(const char*, int, const char*, const char*, long long*);
    void  (*freeString)(char*);
} incycore_t;

static incycore_t* incy_open(const char* path) {
    void* h = dlopen(path, RTLD_NOW | RTLD_LOCAL);
    if (!h) return NULL;
    incycore_t* c = calloc(1, sizeof(incycore_t));
    if (!c) { dlclose(h); return NULL; }
    c->initMemory  = (void  (*)(void))                      dlsym(h, "IncycoreInitMemory");
    c->version     = (char* (*)(void))                     dlsym(h, "IncycoreVersion");
    c->setAssets   = (void  (*)(const char*))               dlsym(h, "IncycoreSetAssetsPath");
    c->xrayStart   = (char* (*)(const char*))               dlsym(h, "IncycoreXrayStart");
    c->xrayStop    = (char* (*)(void))                      dlsym(h, "IncycoreXrayStop");
    c->xrayRunning = (int   (*)(void))                      dlsym(h, "IncycoreXrayIsRunning");
    c->pingProxy   = (char* (*)(int, const char*, const char*, long long*)) dlsym(h, "IncycorePingProxy");
    c->pingConfig  = (char* (*)(const char*, int, const char*, const char*, long long*)) dlsym(h, "IncycorePingConfig");
    c->freeString  = (void  (*)(char*))                     dlsym(h, "IncycoreFreeString");
    return c;
}

static char* incy_version(incycore_t* c)   { return c->version(); }
static void  incy_assets(incycore_t* c, const char* d) { c->setAssets(d); }
static char* incy_start(incycore_t* c, const char* cfg) { return c->xrayStart(cfg); }
static char* incy_stop(incycore_t* c)      { return c->xrayStop(); }
static int   incy_running(incycore_t* c)   { return c->xrayRunning(); }
static char* incy_ping(incycore_t* c, int to, const char* a, const char* t, long long* ms) {
    return c->pingProxy(to, a, t, ms);
}
static char* incy_pingcfg(incycore_t* c, const char* cfg, int to, const char* t, const char* a, long long* ms) {
    return c->pingConfig(cfg, to, t, a, ms);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

type unixCore struct {
	c *C.incycore_t
}

func openCore(libPath string) (Core, error) {
	cp := C.CString(libPath)
	defer C.free(unsafe.Pointer(cp))
	c := C.incy_open(cp)
	if c == nil {
		msg := "dlopen failed"
		if e := C.dlerror(); e != nil {
			msg = C.GoString(e)
		}
		return nil, fmt.Errorf("dlopen %s: %s", libPath, msg)
	}
	if c.version == nil {
		C.dlclose(c.handle)
		C.free(unsafe.Pointer(c))
		return nil, errors.New("incycore exports missing (IncycoreVersion not found)")
	}
	if c.initMemory != nil {
		// cgo maps C function-pointer struct fields to *[0]byte;
		// the field value is the function address.
		(*(*func())(unsafe.Pointer(c.initMemory)))()
	}
	return &unixCore{c: c}, nil
}

// readString copies and (optionally) frees a returned char*.
func (u *unixCore) readString(ptr *C.char) string {
	if ptr == nil {
		return ""
	}
	s := C.GoString(ptr)
	if u.c.freeString != nil {
		(*(*func(*C.char))(unsafe.Pointer(u.c.freeString)))(ptr)
	}
	return s
}

func (u *unixCore) Version() (string, error) {
	ptr := C.incy_version(u.c)
	if ptr == nil {
		return "", fmt.Errorf("IncycoreVersion returned NULL")
	}
	return u.readString(ptr), nil
}

func (u *unixCore) SetAssetsPath(dir string) error {
	cd := C.CString(dir)
	defer C.free(unsafe.Pointer(cd))
	C.incy_assets(u.c, cd)
	return nil
}

func (u *unixCore) Start(configJSON string) error {
	cc := C.CString(configJSON)
	defer C.free(unsafe.Pointer(cc))
	msg := u.readString(C.incy_start(u.c, cc))
	if C.incy_running(u.c) != 0 {
		return nil
	}
	if msg != "" {
		return fmt.Errorf("xray start: %s", msg)
	}
	return fmt.Errorf("xray start failed (not running)")
}

func (u *unixCore) Stop() error {
	msg := u.readString(C.incy_stop(u.c))
	if C.incy_running(u.c) == 0 || msg == "" {
		return nil
	}
	return fmt.Errorf("xray stop: %s", msg)
}

func (u *unixCore) IsRunning() bool {
	return C.incy_running(u.c) != 0
}

func (u *unixCore) Ping(proxyAddr, testURL string, timeoutSec int) (int64, error) {
	var ms C.longlong
	a := C.CString(proxyAddr)
	defer C.free(unsafe.Pointer(a))
	t := C.CString(testURL)
	defer C.free(unsafe.Pointer(t))
	msg := u.readString(C.incy_ping(u.c, C.int(timeoutSec), a, t, &ms))
	if ms > 0 {
		return int64(ms), nil
	}
	if msg != "" {
		return 0, errors.New(msg)
	}
	return 0, fmt.Errorf("ping failed (no latency reported)")
}

func (u *unixCore) PingConfig(configJSON string, timeoutSec int, testURL string) (int64, error) {
	var ms C.longlong
	cc := C.CString(configJSON)
	defer C.free(unsafe.Pointer(cc))
	t := C.CString(testURL)
	defer C.free(unsafe.Pointer(t))
	a := C.CString("")
	defer C.free(unsafe.Pointer(a))
	msg := u.readString(C.incy_pingcfg(u.c, cc, C.int(timeoutSec), t, a, &ms))
	if ms > 0 {
		return int64(ms), nil
	}
	if msg != "" {
		return 0, errors.New(msg)
	}
	return 0, fmt.Errorf("ping failed (no latency reported)")
}

func (u *unixCore) Close() error {
	C.dlclose(u.c.handle)
	C.free(unsafe.Pointer(u.c))
	return nil
}

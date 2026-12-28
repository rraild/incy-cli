//go:build !windows

package bridge

/*
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

// Raw export calls with fixed arities. The exports are ordinary C
// functions, so each arity needs its own typed wrapper; arguments are
// passed as uintptr_t and land in the same registers the C ABI wants.
static uintptr_t raw_call(void* fn, int nargs, uintptr_t* a) {
	switch (nargs) {
	case 0:
		return ((uintptr_t (*)(void))fn)();
	case 1:
		return ((uintptr_t (*)(uintptr_t))fn)(a[0]);
	case 2:
		return ((uintptr_t (*)(uintptr_t, uintptr_t))fn)(a[0], a[1]);
	case 3:
		return ((uintptr_t (*)(uintptr_t, uintptr_t, uintptr_t))fn)(a[0], a[1], a[2]);
	case 4:
		return ((uintptr_t (*)(uintptr_t, uintptr_t, uintptr_t, uintptr_t))fn)(a[0], a[1], a[2], a[3]);
	case 5:
		return ((uintptr_t (*)(uintptr_t, uintptr_t, uintptr_t, uintptr_t, uintptr_t))fn)(a[0], a[1], a[2], a[3], a[4]);
	}
	return 0;
}

// up reinterprets an integer as a char* without a Go-side pointer cast.
static char* up(uintptr_t p) { return (char*)p; }
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// RawCall loads the library and performs a single raw export call —
// a diagnostic for pinning down which export (or the first call itself)
// misbehaves. Arguments: string → char*, int → integer, *int64 →
// pointer. Returns the first return register (for char*-returning
// exports). The dlopen handle is intentionally not closed — the core
// may hold runtime state between calls.
func RawCall(libPath, name string, args ...any) (uintptr, error) {
	cpath := C.CString(libPath)
	defer C.free(unsafe.Pointer(cpath))
	h := C.dlopen(cpath, C.RTLD_NOW|C.RTLD_LOCAL)
	if h == nil {
		return 0, fmt.Errorf("dlopen %s", libPath)
	}
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	fn := C.dlsym(h, cname)
	if fn == nil {
		return 0, fmt.Errorf("dlsym %s: %s", name, C.GoString(C.dlerror()))
	}

	var strs []*C.char
	defer func() {
		for _, s := range strs {
			C.free(unsafe.Pointer(s))
		}
	}()
	cargs := make([]C.uintptr_t, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case string:
			s := C.CString(v)
			strs = append(strs, s)
			cargs[i] = C.uintptr_t(uintptr(unsafe.Pointer(s)))
		case int:
			cargs[i] = C.uintptr_t(v)
		case *int64:
			cargs[i] = C.uintptr_t(uintptr(unsafe.Pointer(v)))
		}
	}
	var arrPtr *C.uintptr_t
	if len(cargs) > 0 {
		arrPtr = &cargs[0]
	}
	return uintptr(C.raw_call(fn, C.int(len(args)), arrPtr)), nil
}

// RawString reads a NUL-terminated C string returned by a raw call.
func RawString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	return C.GoString(C.up(C.uintptr_t(ptr)))
}

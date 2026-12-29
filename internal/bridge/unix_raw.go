//go:build linux || darwin

package bridge

import (
	"fmt"

	"github.com/ebitengine/purego"
)

// RawCall is used only by the single-process __probe diagnostic.
func RawCall(path, name string, args ...any) (uintptr, error) {
	loadedCore.Lock()
	defer loadedCore.Unlock()
	h, err := loadLibrary(path)
	if err != nil {
		return 0, err
	}
	addr, err := purego.Dlsym(h, name)
	if err != nil {
		return 0, err
	}
	for _, arg := range args {
		switch arg.(type) {
		case int, string, *int64:
		default:
			return 0, fmt.Errorf("unsupported argument %T", arg)
		}
	}
	var call func(...any) uintptr
	purego.RegisterFunc(&call, addr)
	return call(args...), nil
}

// RawString copies a diagnostic result from the native address returned
// in the first register. Only call this for exports returning char*.
func RawString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	var strlen func(uintptr) uintptr
	var memcpy func(*byte, uintptr, uintptr) uintptr
	purego.RegisterLibFunc(&strlen, purego.RTLD_DEFAULT, "strlen")
	purego.RegisterLibFunc(&memcpy, purego.RTLD_DEFAULT, "memcpy")
	n := strlen(ptr)
	if n == 0 {
		return ""
	}
	b := make([]byte, n)
	memcpy(&b[0], ptr, n)
	return string(b)
}

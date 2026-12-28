//go:build windows

package cli

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Console mode bits (wincon.h).
const (
	procInput      = 0x0001
	lineInput      = 0x0002
	echoInput      = 0x0004
	mouseInput     = 0x0010
	quickEdit      = 0x0040
	extendedFlags  = 0x0080
	virtualTermIn  = 0x0200
	virtualTermOut = 0x0004
)

var (
	k32             = syscall.NewLazyDLL("kernel32.dll")
	getConsoleModeP = k32.NewProc("GetConsoleMode")
	setConsoleModeP = k32.NewProc("SetConsoleMode")
)

// isTTY reports whether stdout is a console.
func isTTY() bool {
	var mode uint32
	r, _, _ := getConsoleModeP.Call(uintptr(os.Stdout.Fd()), uintptr(unsafe.Pointer(&mode)))
	return r != 0
}

// rawMode puts the console into raw key mode: no line buffering, no
// echo, arrows delivered as VT sequences, Ctrl+C as a 0x03 byte.
// Returns a restore func; a non-console stdin degrades to cooked.
func rawMode() (func(), error) {
	in, out := os.Stdin.Fd(), os.Stdout.Fd()
	var inMode, outMode uint32
	if r, _, _ := getConsoleModeP.Call(uintptr(in), uintptr(unsafe.Pointer(&inMode))); r == 0 {
		return func() {}, nil
	}
	getConsoleModeP.Call(uintptr(out), uintptr(unsafe.Pointer(&outMode)))
	newIn := (inMode &^ (procInput | lineInput | echoInput | mouseInput | quickEdit)) |
		extendedFlags | virtualTermIn
	newOut := outMode | virtualTermOut | 1
	if r, _, err := setConsoleModeP.Call(in, uintptr(newIn)); r == 0 {
		return nil, err
	}
	if r, _, err := setConsoleModeP.Call(out, uintptr(newOut)); r == 0 && isTTY() {
		setConsoleModeP.Call(in, uintptr(inMode))
		return nil, err
	}
	return func() {
		setConsoleModeP.Call(uintptr(in), uintptr(inMode))
		setConsoleModeP.Call(uintptr(out), uintptr(outMode))
	}, nil
}

// The scrollback buffer may be thousands of lines high in conhost.
func termSize() (int, int) {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Handle(os.Stdout.Fd()), &info) != nil {
		return 100, 30
	}
	r := info.Window
	return int(r.Right-r.Left) + 1, int(r.Bottom-r.Top) + 1
}

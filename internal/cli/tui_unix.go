//go:build !windows

package cli

import (
	"os"
	"syscall"
	"unsafe"
)

// isTTY reports whether stdin is a terminal.
func isTTY() bool {
	var t termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdin.Fd(),
		ioctlReadTermios, uintptr(unsafe.Pointer(&t)))
	return errno == 0
}

// rawMode puts the terminal into raw key mode (no canonical line
// buffering, no echo). Returns a restore func; a non-terminal stdin
// degrades to cooked.
func rawMode() (func(), error) {
	fd := os.Stdin.Fd()
	var old termios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd,
		ioctlReadTermios, uintptr(unsafe.Pointer(&old))); errno != 0 {
		return func() {}, nil
	}
	raw := old
	raw.Lflag &^= isig | icanon | echo
	raw.Cc[vmin] = 1
	raw.Cc[vtime] = 0
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd,
		ioctlWriteTermios, uintptr(unsafe.Pointer(&raw))); errno != 0 {
		return func() {}, errno
	}
	return func() {
		syscall.Syscall(syscall.SYS_IOCTL, fd, ioctlWriteTermios,
			uintptr(unsafe.Pointer(&old)))
	}, nil
}

// termSize returns the terminal size in cells.
func termSize() (w, h int) {
	var ws struct{ rows, cols, xpix, ypix uint16 }
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(),
		tiocgwinsz, uintptr(unsafe.Pointer(&ws)))
	if errno != 0 || ws.cols == 0 || ws.rows == 0 {
		return 100, 30
	}
	return int(ws.cols), int(ws.rows)
}

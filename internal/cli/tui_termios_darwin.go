//go:build darwin

package cli

// lflag bits and ioctl numbers (darwin). Lflag sits at the same offset
// as on linux, which is all rawMode needs.
const (
	isig   = 0o1
	icanon = 0o2
	echo   = 0o10
	vmin   = 6
	vtime  = 5

	ioctlReadTermios  = 0x40487413 // TIOCGETA
	ioctlWriteTermios = 0x80487413 // TIOCSETA
	tiocgwinsz        = 0x40087468 // TIOCGWINSZ
)

// termios mirrors the darwin C struct (c_cc is 20 entries here).
type termios struct {
	Iflag, Oflag, Cflag, Lflag uint32
	Cc                         [20]uint8
	Ispeed, Ospeed             uint32
}

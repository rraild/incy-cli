//go:build linux

package cli

// lflag bits and ioctl numbers (linux, amd64/arm64).
const (
	isig   = 0o1
	icanon = 0o2
	echo   = 0o10
	vmin   = 6
	vtime  = 5

	ioctlReadTermios  = 0x5401 // TCGETS
	ioctlWriteTermios = 0x5402 // TCSETS
	tiocgwinsz        = 0x5413 // TIOCGWINSZ
)

// termios mirrors the C struct: four tcflags, c_cc[19], two speeds.
// Only Lflag is touched by rawMode, and it sits at the same offset on
// every platform we support.
type termios struct {
	Iflag, Oflag, Cflag, Lflag uint32
	Cc                         [19]uint8
	Ispeed, Ospeed             uint32
}

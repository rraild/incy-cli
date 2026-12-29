package cli

import "golang.org/x/sys/unix"

const ioctlReadTermios, ioctlWriteTermios = unix.TIOCGETA, unix.TIOCSETA

package cli

import "fmt"

const (
	reset = "\x1b[0m"
	bold  = "\x1b[1m"
)

func fg(rgb int) string { return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", rgb>>16, rgb>>8&255, rgb&255) }
func bg(rgb int) string { return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", rgb>>16, rgb>>8&255, rgb&255) }

var (
	surface         = bg(0x181a1c)
	body            = fg(0xe2e5e7)
	muted           = fg(0x9ba4ab)
	border          = fg(0x42474b)
	focus           = fg(0x727c82)
	accent          = bold + fg(0xf2f4f5)
	green           = fg(0x77dfbb)
	warning         = fg(0xf0b67a)
	selected        = fg(0xf6faf9) + bg(0x2c4040)
	activeSelected  = fg(0x86efc9) + bg(0x2c4040)
	selectionDetail = fg(0xc2cece) + bg(0x2c4040)
	keyHint         = fg(0xb4bdc2)
	primaryHint     = fg(0xf4f6f7) + bg(0x373c40)
	dim             = fg(0x4a4f53)
)

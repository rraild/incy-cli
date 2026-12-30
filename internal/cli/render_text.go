package cli

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/rivo/uniseg"
)

var terminalCSI = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

// Treat names and native errors as plain text, never terminal commands.
func plainText(s string) string {
	if strings.Contains(s, "\x1b[") {
		s = terminalCSI.ReplaceAllString(s, "")
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func fit(s string, n int) string {
	text, width := clipCells(s, n)
	return text + strings.Repeat(" ", max(0, n-width))
}

// clip shortens plain text to at most n terminal cells, strips control
// characters and adds an ellipsis when something was cut.
func clip(s string, n int) string {
	text, _ := clipCells(s, n)
	return text
}

// Return the measured width too, so padding never needs a second scan.
func clipCells(s string, n int) (string, int) {
	if n <= 0 {
		return "", 0
	}
	s = plainText(s)
	if width := uniseg.StringWidth(s); width <= n {
		return s, width
	}
	g := uniseg.NewGraphemes(s)
	end, used := 0, 0
	for g.Next() {
		if used+g.Width() >= n {
			break
		}
		used += g.Width()
		_, end = g.Positions()
	}
	return s[:end] + "…", used + 1
}

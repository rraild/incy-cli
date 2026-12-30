package cli

import (
	"os"
	"unicode"
	"unicode/utf8"
)

// tuiKey is one logical key press.
type tuiKey int

const (
	keyIgnore tuiKey = iota
	keyQuit
	keyUp
	keyDown
	keyLeft
	keyRight
	keyLanguage
	keyEnter
	keyPing
	keyRefresh
	keyInstall
	keySearch
	keyFavorite
	keyOnlyFavorites
	keySort
	keyRouting
	keyApps
	keyTab
	keyEsc
	keyBackspace
	keyText // a printable rune, stored in tuiEvent.r
)

// tuiEvent is one decoded key press: a named key or a typed rune.
type tuiEvent struct {
	key tuiKey
	r   rune
}

// Map physical keys only in command mode. Search queries and paths receive
// the original runes, including punctuation and case.
func shortcutRune(r rune) rune {
	const latin = "qwertyuiop[]asdfghjkl;'zxcvbnm,./"
	for i, key := range []rune("йцукенгшщзхъфывапролджэячсмитьбю.") {
		if key == unicode.ToLower(r) {
			return rune(latin[i])
		}
	}
	return unicode.ToLower(r)
}

func normalKey(r rune) tuiKey {
	switch shortcutRune(r) {
	case 'q':
		return keyQuit
	case 'p':
		return keyPing
	case 'r':
		return keyRefresh
	case 'i':
		return keyInstall
	case '/':
		return keySearch
	case 'f':
		return keyFavorite
	case 'v':
		return keyOnlyFavorites
	case 's':
		return keySort
	case 't':
		return keyRouting
	case 'a':
		return keyApps
	case 'l':
		return keyLanguage
	}
	return keyIgnore
}

func readKeys() []tuiEvent {
	var buf [512]byte
	n, err := os.Stdin.Read(buf[:])
	if err != nil || n <= 0 {
		return nil
	}
	return parseKeys(buf[:n])
}

// parseKeys decodes a chunk of terminal bytes into events. VT sequences
// (arrows ESC [ A / ESC [ B, cursor-mode ESC O A) become named keys; any
// other printable rune becomes keyText so the search field can see it and
// the model decides whether it is a command or typed text.
func parseKeys(b []byte) []tuiEvent {
	var evs []tuiEvent
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == 0x1b:
			if i+1 < len(b) && (b[i+1] == '[' || b[i+1] == 'O') {
				j := i + 2
				for j < len(b) && b[j] >= 0x20 && b[j] <= 0x3f {
					j++
				}
				if j < len(b) {
					switch b[j] {
					case 'A':
						evs = append(evs, tuiEvent{key: keyUp})
					case 'B':
						evs = append(evs, tuiEvent{key: keyDown})
					case 'C':
						evs = append(evs, tuiEvent{key: keyRight})
					case 'D':
						evs = append(evs, tuiEvent{key: keyLeft})
					default:
						evs = append(evs, tuiEvent{key: keyIgnore})
					}
					i = j + 1
					continue
				}
			}
			evs = append(evs, tuiEvent{key: keyEsc})
			i++
		case c == '\r' || c == '\n':
			if c == '\r' && i+1 < len(b) && b[i+1] == '\n' {
				i++
			}
			evs = append(evs, tuiEvent{key: keyEnter})
			i++
		case c == '\t':
			evs = append(evs, tuiEvent{key: keyTab})
			i++
		case c == 0x03:
			evs = append(evs, tuiEvent{key: keyQuit})
			i++
		case c == 0x7f || c == 0x08:
			evs = append(evs, tuiEvent{key: keyBackspace})
			i++
		default:
			r, size := utf8.DecodeRune(b[i:])
			i += size
			if r == utf8.RuneError && size == 1 {
				continue
			}
			if unicode.IsPrint(r) {
				evs = append(evs, tuiEvent{key: keyText, r: r})
			}
		}
	}
	return evs
}

func keyEvents() <-chan []tuiEvent {
	keys := make(chan []tuiEvent)
	go func() {
		defer close(keys)
		for {
			ks := readKeys()
			if ks == nil {
				return
			}
			keys <- ks
		}
	}()
	return keys
}

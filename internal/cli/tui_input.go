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
	keyEnter
	keyPing
	keyRefresh
	keyInstall
	keySearch
	keyFavorite
	keyOnlyFavorites
	keySort
	keyRouting
	keyEsc
	keyBackspace
	keyText // a printable rune, stored in tuiEvent.r
)

// tuiEvent is one decoded key press: a named key or a typed rune.
type tuiEvent struct {
	key tuiKey
	r   rune
}

// normalKey maps a typed rune to a command. Latin letters and the matching
// Russian layout keys are accepted, so hotkeys work without switching layout.
func normalKey(r rune) tuiKey {
	switch r {
	case 'q', 'Q', 'й', 'Й':
		return keyQuit
	case 'p', 'P', 'з', 'З':
		return keyPing
	case 'r', 'R', 'к', 'К':
		return keyRefresh
	case 'i', 'I', 'ш', 'Ш':
		return keyInstall
	case '/':
		return keySearch
	case 'f', 'F', 'а', 'А':
		return keyFavorite
	case 'v', 'V', 'м', 'М':
		return keyOnlyFavorites
	case 's', 'S', 'ы', 'Ы':
		return keySort
	case 't', 'T', 'е', 'Е':
		return keyRouting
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

package cli

import (
	"reflect"
	"testing"
)

func TestKeys(t *testing.T) {
	got := parseKeys([]byte("\x1b[B\x1b[A\r\npRq"))
	want := []tuiEvent{
		{key: keyDown}, {key: keyUp}, {key: keyEnter},
		{key: keyText, r: 'p'}, {key: keyText, r: 'R'}, {key: keyText, r: 'q'},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("key decoding: %#v", got)
	}
	// Esc alone, both backspace codes and a Cyrillic UTF-8 rune.
	got = parseKeys([]byte{0x1b, 0x7f, 0x08, 0xd0, 0xbf})
	want = []tuiEvent{{key: keyEsc}, {key: keyBackspace}, {key: keyBackspace}, {key: keyText, r: 'п'}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("edit keys: %#v", got)
	}
	// Ctrl+C always quits, even while typing.
	if got := parseKeys([]byte{0x03}); !reflect.DeepEqual(got, []tuiEvent{{key: keyQuit}}) {
		t.Fatalf("ctrl+c: %#v", got)
	}
	// Cursor-mode arrows (ESC O A/B) and longer CSI sequences.
	if got := parseKeys([]byte("\x1bOA\x1bOB\x1b[3~")); !reflect.DeepEqual(got, []tuiEvent{{key: keyUp}, {key: keyDown}, {key: keyIgnore}}) {
		t.Fatalf("ss3 arrows: %#v", got)
	}
}

package cli

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var countryNames = []struct{ name, code string }{
	{"Германия", "DE"}, {"Germany", "DE"},
	{"Польша", "PL"}, {"Poland", "PL"},
	{"Нидерланды", "NL"}, {"Netherlands", "NL"},
	{"Швеция", "SE"}, {"Sweden", "SE"},
	{"Антарктика", "AQ"}, {"Антарктида", "AQ"}, {"Antarctica", "AQ"},
	{"США", "US"}, {"USA", "US"}, {"United States", "US"},
}

var countryFlag = regexp.MustCompile(`[🇦-🇿]{2}\x{FE0F}?`)

func startsWithWord(s, word string) bool {
	if len(s) < len(word) || !strings.EqualFold(s[:len(word)], word) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[len(word):])
	return len(s) == len(word) || unicode.IsSpace(r) || unicode.IsPunct(r) || r == '·'
}

// Convert pairs of regional indicators anywhere in a display label. Keep the
// original name for selection, search, fingerprints and machine-readable output.
func displayServerName(name string) string {
	name = strings.TrimSpace(plainText(name))
	if flags := countryFlag.FindAllStringIndex(name, -1); len(flags) > 0 {
		var b strings.Builder
		last := 0
		for _, pos := range flags {
			flag := []rune(name[pos[0]:pos[1]])
			code := string([]rune{'A' + flag[0] - '🇦', 'A' + flag[1] - '🇦'})
			b.WriteString(name[last:pos[0]])
			last = pos[1]
			right := strings.TrimLeftFunc(name[last:], unicode.IsSpace)
			left := strings.TrimRightFunc(b.String(), unicode.IsSpace)
			if left == code || strings.HasSuffix(left, " "+code) || startsWithWord(right, code) {
				continue
			}
			if b.Len() > 0 && len(left) == b.Len() {
				b.WriteByte(' ')
			}
			b.WriteString(code)
			if right != "" && len(right) == len(name)-last {
				b.WriteByte(' ')
			}
		}
		b.WriteString(name[last:])
		return strings.TrimSpace(b.String())
	}
	for _, country := range countryNames {
		if startsWithWord(name, country.name) {
			if startsWithWord(strings.TrimSpace(name[len(country.name):]), country.code) {
				return name
			}
			return country.code + " " + name
		}
	}
	return name
}

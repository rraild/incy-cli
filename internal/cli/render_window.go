package cli

import (
	"fmt"
	"strings"

	"github.com/rivo/uniseg"
)

// Only the renderer emits terminal sequences. Keep styles separate from text
// so clipping, placing windows and measuring columns all use terminal cells.
type span struct{ style, text string }
type uiLine []span
type uiRows []uiLine

func line(style, text string) uiLine { return uiLine{{style, text}} }

func (r *uiRows) draw(style, text string) { *r = append(*r, line(style, text)) }

func (l uiLine) fit(w int) uiLine {
	out := make(uiLine, 0, len(l)+1)
	for _, s := range l {
		if w <= 0 {
			break
		}
		text, n := clipCells(s.text, w)
		out = append(out, span{s.style, text})
		w -= n
	}
	if w > 0 {
		style := ""
		if len(l) != 0 && l[0].style == selected {
			style = selected
		}
		out = append(out, span{style, strings.Repeat(" ", w)})
	}
	return out
}

// One absolute write per row, with the terminal's last column left unused.
func (r uiRows) frame(w, h int) string {
	base := reset + surface
	var b strings.Builder
	for y, row := range r[:min(len(r), max(h, 0))] {
		fmt.Fprintf(&b, "\x1b[%d;1H%s\x1b[2K", y+1, base)
		last := ""
		for _, s := range row.fit(w) {
			if s.text == "" {
				continue
			}
			style := s.style
			if style == "" {
				style = body
			}
			if style != last {
				if last != "" {
					b.WriteString(base)
				}
				b.WriteString(style)
				last = style
			}
			b.WriteString(s.text)
		}
	}
	b.WriteString(base + "\x1b[J" + reset)
	return b.String()
}

// A window includes both borders in its width. Callers supply the interior
// rows; the title and optional right-aligned counter share the upper border.
func window(w int, title, count, edge string, rows uiRows) uiRows {
	if count != "" {
		count = " " + clip(count, w-10) + " "
	}
	title = " " + clip(title, w-7-uniseg.StringWidth(count)) + " "
	rule := strings.Repeat("─", w-4-uniseg.StringWidth(title+count))
	top := uiLine{{edge, "╭─"}, {accent, title}, {edge, rule}, {muted, count}, {edge, "─╮"}}
	out := uiRows{top}
	for _, l := range rows {
		row := append(line(edge, "│"), l.fit(w-2)...)
		out = append(out, append(row, span{edge, "│"}))
	}
	out.draw(edge, "╰"+strings.Repeat("─", w-2)+"╯")
	return out
}

// A background grapheme straddling a dialog edge must disappear completely,
// without shifting either the dialog or the text to its right.
func (l uiLine) behind(w, left, right int) (string, string) {
	var b strings.Builder
	for _, s := range l.fit(w) {
		b.WriteString(s.text)
	}
	text := b.String()
	g := uniseg.NewGraphemes(text)
	col, end := 0, 0
	for g.Next() {
		start, next := g.Positions()
		if col >= right {
			return fit(text[:end], left), strings.Repeat(" ", col-right) + text[start:]
		}
		col += g.Width()
		if col <= left {
			end = next
		}
	}
	return fit(text[:end], left), strings.Repeat(" ", w-right)
}

func (r uiRows) overlay(w, dialogW int, dialog uiRows) {
	left, top := (w-dialogW)/2, (len(r)-len(dialog))/2
	for y, row := range r {
		i := y - top
		if i < 0 || i >= len(dialog) {
			for j := range row {
				row[j].style = dim
			}
			continue
		}
		before, after := row.behind(w, left, left+dialogW)
		r[y] = append(line(dim, before), dialog[i]...)
		r[y] = append(r[y], span{dim, after})
	}
}

// Keep one cell between shortcuts. Add right padding only if the entire
// row fits, so the last label doesn't lose a letter on narrow screens.
func keyHints(text string, w int) uiLine {
	var row uiLine
	keys := strings.Split(strings.TrimSpace(text), "  ")
	pad := ""
	if uniseg.StringWidth(text)+len(keys) <= w {
		pad = " "
	}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		style := keyHint
		if strings.HasPrefix(key, "Enter ") {
			style = primaryHint
		}
		if len(row) > 0 {
			row = append(row, span{"", " "})
		}
		row = append(row, span{style, " " + key + pad})
	}
	return row
}

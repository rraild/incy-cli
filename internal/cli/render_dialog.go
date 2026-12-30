package cli

import (
	"fmt"
	"strings"

	"github.com/rivo/uniseg"
)

func (m *tuiModel) dialog(w, h int) (int, uiRows) {
	if p := m.apps; p != nil {
		if w < 26 || h < 8 {
			return w, p.rows(w, h, false)
		}
		if w >= 74 {
			w = min(w-6, 102)
		}
		if h >= 14 {
			h = min(h-4, 26)
		}
		rows := p.rows(w-2, h-2, true)
		return w, window(w, "Per App Proxy", "", focus, rows)
	}
	w = min(w, 66)
	inner := w - 2
	var rows uiRows
	title, count := m.tr("Служба Windows", "Windows service"), ""
	if m.pickRouting {
		title = m.tr("Профиль маршрутизации INCY", "INCY routing profile")
		if w < 44 {
			title = m.tr("Профиль", "Profile")
		}
		n := len(m.routingList)
		count = fmt.Sprintf("%d/%d", min(m.routingPick+1, n), n)
		visible := min(n, 14, h-5)
		m.drawProfiles(rows.draw, inner, visible)
		if m.msg != "" {
			rows.draw(warning, " "+m.msg)
		} else {
			rows.draw(muted, m.tr("   ✓ текущий профиль", "   ✓ current profile"))
		}
	} else {
		question := m.tr("Установить службу и сохранить копию профилей INCY?", "Install the service and copy INCY profiles?")
		if m.serviceReady {
			question = m.tr("Обновить профили и геоданные службы из INCY?", "Refresh service profiles and geodata from INCY?")
		}
		// The full question and both choices fit even at 25×6.
		text := ""
		for _, word := range strings.Fields(question) {
			if uniseg.StringWidth(text+" "+word) > inner-1 {
				rows.draw(body, text)
				text = ""
			}
			text += " " + word
		}
		rows.draw(body, text)
		if h >= 10 {
			note := m.tr(" Windows запросит права администратора", " Windows will ask for administrator approval")
			if uniseg.StringWidth(note) > inner {
				note = m.tr(" Нужны права админа", " Admin rights required")
			}
			rows.draw(muted, note)
		}
	}
	if len(rows)+5 <= h {
		rows = append(uiRows{nil}, rows...)
		rows = append(rows, nil)
	}
	rows = append(rows, keyHints(m.helpLines(inner, 1)[0], inner))
	return w, window(w, title, count, focus, rows)
}

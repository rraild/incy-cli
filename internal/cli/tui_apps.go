package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rivo/uniseg"
	"incy-cli/internal/prefs"
)

type appTab int

const (
	processTab appTab = iota
	installedTab
	pathTab
	tabCount
)

type appPosition struct {
	query, current string
	onlySelected   bool
}

// Edits are staged until Enter. Refreshing running processes must not drop
// selected programs that have since exited or are currently filtered out.
type appPicker struct {
	language
	tab, previous        appTab
	positions            [tabCount]appPosition
	installed            appCatalog
	original, draft      prefs.PerApp
	running, items, view []string
	idx, scroll          int
	search, onlySelected bool
	query, input, msg    string
}

func (m *tuiModel) openApps() {
	a, err := prefs.LoadPerApp(m.appPaths().PrefsPath())
	if err != nil {
		m.msg = err.Error()
		return
	}
	m.apps = &appPicker{original: a, draft: a.Clone(), language: m.language}
	m.apps.refresh()
}

func (p *appPicker) refresh() {
	if p.tab == installedTab {
		p.installed = installedApps(p.language)
		p.rebuild(p.current())
		return
	}
	apps, err := runningApps()
	if err != nil {
		p.msg = p.tr("Список процессов: ", "Processes: ") + err.Error()
	} else {
		p.running = apps
	}
	p.rebuild(p.current())
}

func (p *appPicker) switchTab(next appTab) {
	if p.tab != pathTab {
		p.previous = p.tab
		p.positions[p.tab] = appPosition{p.query, p.current(), p.onlySelected}
	}
	p.tab, p.search, p.scroll = next, false, 0
	pos := p.positions[next]
	p.query, p.onlySelected = pos.query, pos.onlySelected
	if next == installedTab && p.installed == nil {
		p.installed = installedApps(p.language)
	}
	p.rebuild(pos.current)
}

func (p *appPicker) current() string {
	if p.idx >= len(p.view) {
		return ""
	}
	return p.view[p.idx]
}

func (p *appPicker) rebuild(keep string) {
	if p.tab == installedTab {
		p.items = p.installed.paths()
		p.filter(keep)
		return
	}
	p.items = nil
	seen := map[string]bool{}
	lists := [][]string{p.draft.Apps}
	if p.tab == processTab {
		lists = append(lists, p.running)
	}
	for _, list := range lists {
		for _, app := range list {
			key := prefs.AppKey(app)
			if !seen[key] {
				p.items = append(p.items, app)
				seen[key] = true
			}
		}
	}
	p.filter(keep)
}

func (p *appPicker) filter(keep string) {
	p.view = nil
	p.idx = 0
	words := strings.Fields(strings.ToLower(filepath.ToSlash(p.query)))
next:
	for _, app := range p.items {
		if p.onlySelected && p.draft.Index(app) < 0 {
			continue
		}
		text := strings.ToLower(filepath.ToSlash(app))
		if p.tab == installedTab {
			text += " " + strings.ToLower(p.installed[prefs.AppKey(app)].name)
		}
		for _, word := range words {
			if !strings.Contains(text, word) {
				continue next
			}
		}
		if prefs.AppKey(app) == prefs.AppKey(keep) {
			p.idx = len(p.view)
		}
		p.view = append(p.view, app)
	}
}

func (m *tuiModel) handleAppKey(ev tuiEvent) {
	p := m.apps
	p.msg = ""
	switch ev.key {
	case keyLeft:
		p.switchTab((p.tab + tabCount - 1) % tabCount)
		return
	case keyRight:
		p.switchTab((p.tab + 1) % tabCount)
		return
	}
	if p.search || p.tab == pathTab {
		p.edit(ev)
		return
	}
	app := p.current()
	switch ev.key {
	case keyEsc:
		m.apps = nil
		m.msg = ""
	case keyEnter:
		if !p.original.Equal(p.draft) {
			if err := prefs.SavePerApp(m.appPaths().PrefsPath(), p.original, p.draft); err != nil {
				p.msg = p.appError(err).Error()
				return
			}
			m.loadRouting()
			m.msg = m.appsSaved(m.serviceReady)
			if m.gui {
				m.msg += m.tr(" · GUI может перезаписать выбор", " · Desktop may overwrite changes")
			}
		}
		m.apps = nil
	case keyUp:
		p.idx = max(0, p.idx-1)
	case keyDown:
		p.idx = min(p.idx+1, max(0, len(p.view)-1))
	case keyText:
		switch shortcutRune(ev.r) {
		case 'l':
			p.msg = m.toggleLanguage(m.favPath)
			p.language = m.language
			m.msg = ""
			p.installed = nil
			if p.tab == installedTab {
				p.refresh()
			}
		case 'e':
			p.draft.Enabled = !p.draft.Enabled
		case 'b':
			p.draft.Mode = "bypass"
			p.draft.Enabled = true
		case 'r':
			p.refresh()
		case 'v':
			p.onlySelected = !p.onlySelected
			p.filter(app)
		case '/':
			p.search = true
		case '+', '=':
			p.switchTab(pathTab)
		case ' ', 'm':
			if app == "" {
				return
			}
			i := p.draft.Index(app)
			if i >= 0 {
				app = p.draft.Apps[i]
			}
			if ev.r == ' ' && i >= 0 {
				p.draft.Remove(i)
				if p.onlySelected {
					old := p.idx
					p.filter("")
					p.idx = min(old, max(0, len(p.view)-1))
				}
				return
			}
			mode := ""
			if ev.r != ' ' && filepath.IsAbs(app) && !strings.HasSuffix(app, "/") {
				mode = "name"
				if p.draft.Match[app] == "name" {
					mode = "path"
				}
			}
			if err := p.draft.Add(app, mode); err != nil {
				p.msg = p.appError(err).Error()
			}
		}
	}
}

func (p *appPicker) edit(ev tuiEvent) {
	field := &p.query
	if p.tab == pathTab {
		field = &p.input
	}
	switch ev.key {
	case keyText:
		*field += string(ev.r)
	case keyBackspace:
		if r := []rune(*field); len(r) > 0 {
			*field = string(r[:len(r)-1])
		}
	case keyTab:
		if p.tab == pathTab {
			p.complete()
		}
	case keyEsc:
		if p.search {
			p.query = ""
			p.filter(p.current())
		}
		if p.tab == pathTab {
			p.input = ""
			p.switchTab(p.previous)
		}
		p.search = false
		return
	case keyEnter:
		if p.tab == pathTab {
			app := strings.Trim(strings.TrimSpace(p.input), `"`)
			if err := p.draft.Add(app, ""); err != nil {
				p.msg = p.appError(err).Error()
				return
			}
			p.input = ""
			p.switchTab(processTab)
			p.query = ""
			p.rebuild(app)
		}
		p.search = false
		return
	}
	if p.search {
		p.filter("")
	}
}

// Complete one local path component without invoking a shell or running it.
func (p *appPicker) complete() {
	dir, base := filepath.Split(p.input)
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	if !filepath.IsAbs(dir) || strings.HasPrefix(filepath.ToSlash(dir), "//") {
		p.msg = p.tr("Нужен локальный абсолютный путь", "Enter an absolute local path")
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		p.msg = err.Error()
		return
	}
	var matches []string
	for _, e := range entries {
		if strings.HasPrefix(prefs.AppKey(e.Name()), prefs.AppKey(base)) {
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			matches = append(matches, name)
		}
	}
	switch len(matches) {
	case 0:
		p.msg = p.tr("Нет совпадений", "No matches")
	case 1:
		p.input = filepath.ToSlash(filepath.Join(dir, matches[0]))
		if strings.HasSuffix(matches[0], "/") {
			p.input += "/"
		}
	default:
		p.msg = strings.Join(matches[:min(len(matches), 6)], "  ")
	}
}

// Keep the filename and the insertion point visible for long paths.
func appTail(s string, width int) string {
	s = plainText(s)
	remaining := uniseg.StringWidth(s)
	if remaining <= width {
		return s
	}
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		remaining -= g.Width()
		if remaining < width {
			_, end := g.Positions()
			return "…" + s[end:]
		}
	}
	return ""
}

func (p *appPicker) tabs(w int) uiLine {
	full := []string{p.tr("Все процессы", "All processes"), p.tr("Установленные приложения", "Installed apps"), p.tr("Ввести путь", "Enter path")}
	short := []string{p.tr("Процессы", "Processes"), p.tr("Приложения", "Installed"), p.tr("Путь", "Path")}
	for i, labels := range [][]string{full, short} {
		sep := "  ·  "
		if i == 1 {
			sep = "  "
		}
		labels[p.tab] = "[" + labels[p.tab] + "]"
		if uniseg.StringWidth(" ← "+strings.Join(labels, sep)+" →") <= w {
			row := line(muted, " ← ")
			for i, label := range labels {
				if i > 0 {
					row = append(row, span{border, sep})
				}
				style := muted
				if appTab(i) == p.tab {
					style = accent
				}
				row = append(row, span{style, label})
			}
			return append(row, span{muted, " →"})
		}
	}
	return line(accent, fmt.Sprintf(" ← %d/3 %s →", p.tab+1, short[p.tab]))
}

func (p *appPicker) rows(w, h int, framed bool) uiRows {
	var out uiRows
	draw := out.draw
	style := muted
	if p.draft.Enabled {
		style = green
	}
	summary := p.appSummary(p.draft)
	if framed {
		summary = strings.TrimPrefix(summary, "Per App Proxy · ")
	}
	if uniseg.StringWidth(summary) >= w {
		state := p.tr("выкл", "off")
		if p.draft.Enabled {
			state = p.tr("вкл", "on")
		}
		summary = fmt.Sprintf(p.tr("Приложения: %d · %s", "Apps: %d · %s"), len(p.draft.Apps), state)
	}
	if p.tab != pathTab {
		count := fmt.Sprintf("   %d/%d", min(p.idx+1, len(p.view)), len(p.view))
		if p.onlySelected {
			count += p.tr(" · выбранные", " · selected")
		}
		if uniseg.StringWidth(summary+count) < w {
			summary += count
		}
	}
	draw(style, " "+summary)
	out = append(out, p.tabs(w))
	if p.tab == pathTab {
		label := p.tr(" Имя или путь: ", " Name or path: ")
		draw(selected, label+appTail(p.input, w-uniseg.StringWidth(label)-1)+"▏")
		draw(warning, " "+p.msg)
		if w >= 35 {
			draw(muted, p.tr(" Tab дополнить · / в конце — папка", " Tab complete · end folders with /"))
		} else {
			draw(muted, p.tr(" Tab дополнить путь", " Tab complete path"))
		}
		if w < 31 {
			out = append(out, keyHints(p.tr(" Enter OK  Esc назад", " Enter OK  Esc back"), w))
		} else {
			out = append(out, keyHints(p.tr(" Enter добавить  Esc назад", " Enter add  Esc back"), w))
		}
		return out
	}
	rows := h - 5
	if rows >= 6 {
		draw(border, strings.Repeat("─", w))
		rows--
	}
	if (p.search || p.query != "") && rows > 1 {
		draw(selected, p.searchLine(w))
		rows--
	}
	p.scroll = scrollOffset(p.scroll, p.idx, len(p.view), rows)
	for j := 0; j < rows; j++ {
		i := j + p.scroll
		if i >= len(p.view) {
			if j == 0 {
				draw(muted, p.tr(" Список пуст · + добавить", " No entries · + add"))
			} else {
				draw("", "")
			}
			continue
		}
		app := p.view[i]
		mark, markStyle := "[ ]     ", muted
		if k := p.draft.Index(app); k >= 0 {
			app = p.draft.Apps[k]
			mode := p.tr("путь", "path")
			if p.draft.Match[app] == "name" || !filepath.IsAbs(app) {
				mode = p.tr("имя ", "name")
			} else if p.draft.Match[app] == "" {
				mode = p.tr("авто", "auto")
			}
			mark, markStyle = "[✓] "+mode, green
		}
		cursor, nameStyle, pathStyle := " ", body, muted
		if i == p.idx {
			cursor, markStyle, nameStyle, pathStyle = "›", selected, selected, selectionDetail
		}
		name := filepath.Base(app)
		if p.tab == installedTab {
			name = p.installed[prefs.AppKey(app)].name
		}
		if strings.HasSuffix(app, "/") {
			name += "/"
		}
		row := line(markStyle, cursor+mark+"  ")
		if w >= 52 && filepath.IsAbs(app) {
			column := min(30, w/3)
			parent := filepath.ToSlash(filepath.Dir(strings.TrimSuffix(app, "/")))
			if p.tab == installedTab {
				parent = app
			}
			row = append(row, span{nameStyle, fit(name, column)}, span{pathStyle, "  " + appTail(parent, w-column-14)})
		} else {
			row = append(row, span{nameStyle, name})
		}
		out = append(out, row)
	}
	detail, style := appTail(p.current(), w-1), muted
	if h == 6 && (p.search || p.query != "") {
		detail = strings.TrimSpace(p.searchLine(w))
	}
	if p.draft.Mode != "" && p.draft.Mode != "bypass" {
		detail, style = p.tr("b — сменить режим списка на «без VPN»", "b — switch the list to bypass VPN"), warning
	}
	if p.msg != "" {
		detail, style = p.msg, warning
	}
	draw(style, " "+detail)
	if p.search {
		draw(muted, p.tr(" Поиск по имени или пути", " Search by name or path"))
		return append(out, keyHints(p.tr(" Enter OK  Esc отмена", " Enter OK  Esc cancel"), w))
	}
	controls := p.tr(" e вкл/выкл  Space выбрать  m имя/путь  / поиск  + добавить", " e toggle  Space select  m name/path  / search  + add")
	actions := p.tr(" Enter сохранить  Esc отмена  r обновить  v выбранные  l RU/EN", " Enter save  Esc cancel  r refresh  v selected  l RU/EN")
	if w < 64 {
		controls = p.tr(" e вкл/выкл  Space ✓  / поиск  m имя/путь", " e toggle  Space ✓  / search  m name/path")
		actions = p.tr(" Enter OK  Esc назад  r обновить  l RU/EN", " Enter OK  Esc back  r refresh  l RU/EN")
	}
	if w < 43 {
		controls = p.tr(" e вкл/выкл  Space ✓", " e toggle  Space ✓")
		if w >= 30 {
			controls += p.tr("  / поиск", "  / search")
		}
		actions = p.tr(" Enter OK  Esc назад", " Enter OK  Esc back")
	}
	return append(out, keyHints(controls, w), keyHints(actions, w))
}

func (p *appPicker) searchLine(w int) string {
	label := p.tr(" Поиск: ", " Search: ")
	line := label + appTail(p.query, w-uniseg.StringWidth(label)-1)
	if p.search {
		line += "▏"
	}
	return line
}

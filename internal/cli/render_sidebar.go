package cli

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Use at most five lines per panel on a short screen. Add detail, graphs,
// then breathing room as space permits. Unknown quota data takes no space.
func (m *tuiModel) sidebar(w, h int) uiRows {
	q := m.quota()
	showQuota := q.traffic != "" || q.expiry != ""
	panels := 2
	if showQuota {
		panels++
	}
	extra := h - 5*panels
	graphs := extra > 0 && m.speedOK
	if graphs {
		extra--
	}
	info := m.serverInfo(extra >= 2)
	extra -= max(0, len(info)-3)
	gaps := extra >= panels-1
	if gaps {
		extra -= panels - 1
	}
	pad := extra >= panels*2
	var out uiRows
	add := func(title string, rows uiRows) {
		if len(out) > 0 && gaps {
			out = append(out, nil)
		}
		if pad {
			rows = append(append(uiRows{nil}, rows...), nil)
		}
		out = append(out, window(w, title, "", border, rows)...)
	}
	add(m.tr("Соединение", "Connection"), m.sessionInfo(w, graphs))
	add(m.tr("Выбранный сервер", "Selected server"), info)
	if showQuota {
		add(m.tr("Подписка", "Subscription"), q.rows(w))
	}
	return out
}

func (m *tuiModel) sessionInfo(w int, graphs bool) uiRows {
	var rows uiRows
	st := m.connected
	if st == nil {
		if m.gui {
			rows.draw(warning, m.tr("  ● VPN активен в INCY Desktop", "  ● VPN active in INCY Desktop"))
		} else {
			rows.draw(muted, m.tr("  ○ Нет подключения", "  ○ Disconnected"))
		}
		if !m.tun {
			rows.draw(body, m.tr("  Локальный прокси", "  Local proxy"))
			rows.draw(muted, "  SOCKS5  ·  HTTP")
		} else {
			rows.draw(body, m.tr("  TUN для всей системы", "  System-wide TUN"))
			if m.serviceReady {
				rows.draw(muted, m.tr("  Служба установлена", "  Service installed"))
			} else {
				rows.draw(muted, m.tr("  Без службы · потребуется UAC", "  No service · UAC required"))
			}
		}
		return rows
	}
	if m.missingRoutes {
		rows.draw(warning, m.tr("  Нет маршрутов TUN", "  Missing TUN routes"))
	} else if d, ok := connectedDuration(st.StartedAt, m.currentTime()); ok {
		rows.draw(body, m.tr("  подключено ", "  connected ")+formatDuration(d))
	}
	col := (w - 4) / 2
	if m.speedOK {
		rows = append(rows, uiLine{{green, "  " + fit("↓ "+formatRate(m.speedIn), col)}, {body, "↑ " + formatRate(m.speedOut)}})
		if graphs {
			rows = append(rows, uiLine{{green, "  " + m.rxHistory.graph(col-2) + "  "}, {muted, m.txHistory.graph(col - 2)}})
		}
	} else if strings.EqualFold(st.Mode, "proxy") {
		rows.draw(body, m.tr("  Локальный прокси", "  Local proxy"))
	}
	rows.draw(muted, "  "+fit(fmt.Sprintf("SOCKS5 %d", st.SocksPort), col)+fmt.Sprintf("HTTP %d", st.HTTPPort))
	return rows
}

// Scale each direction to its own recent peak. A flat baseline means idle.
func (s rateSeries) graph(width int) string {
	samples := s[len(s)-width:]
	peak := slices.Max(samples)
	var b strings.Builder
	for _, v := range samples {
		if v == 0 {
			b.WriteRune('·')
		} else {
			b.WriteRune('▁' + rune(math.Round(7*v/peak)))
		}
	}
	return b.String()
}

func (m *tuiModel) serverInfo(expand bool) uiRows {
	i, ok := m.selected()
	if !ok {
		return uiRows{line(muted, m.tr("  Нет выбранного сервера", "  No server selected"))}
	}
	s := m.servers[i]
	rows := uiRows{line(body, "  "+displayServerName(s.Name))}
	if addr := serverAddress(s); addr != "" {
		rows.draw(muted, "  "+addr)
	}
	var parts []string
	field := func(label, value string) {
		if value == "" {
			return
		}
		if expand {
			rows = append(rows, uiLine{{muted, "  " + fit(label, 12)}, {body, value}})
		} else {
			parts = append(parts, value)
		}
	}
	field(m.tr("Протокол", "Protocol"), s.Protocol)
	field(m.tr("Транспорт", "Transport"), s.Network)
	field(m.tr("Защита", "Security"), s.Security)
	if len(parts) > 0 {
		rows.draw(body, "  "+strings.Join(parts, " · "))
	}
	return rows
}

func (q quota) rows(w int) uiRows {
	text, bar := body, muted
	if q.warn {
		text, bar = warning, warning
	}
	var rows uiRows
	if q.traffic != "" {
		rows.draw(text, "  "+q.traffic)
	}
	if q.total > 0 {
		n := w - 6
		used := min(q.total, max(0, q.used))
		filled := int(math.Round(float64(used) / float64(q.total) * float64(n)))
		rows = append(rows, uiLine{{bar, "  " + strings.Repeat("━", filled)}, {border, strings.Repeat("━", n-filled)}})
	}
	if q.expiry != "" {
		rows.draw(text, "  "+q.expiry)
	}
	return rows
}

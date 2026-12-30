package cli

import (
	"fmt"
	"math"
	"strings"
	"time"

	"incy-cli/internal/bridge"
	"incy-cli/internal/incydb"
)

// formatBytes renders a byte count using binary units (1 KB = 1024 B).
func formatBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v, i := float64(n), 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	if v >= 100 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// formatRate renders bytes per second for the live tunnel speed.
func formatRate(bytesPerSec float64) string {
	if bytesPerSec < 0 || math.IsNaN(bytesPerSec) || math.IsInf(bytesPerSec, 0) {
		bytesPerSec = 0
	}
	units := []string{"B/s", "KB/s", "MB/s", "GB/s", "TB/s"}
	v, i := bytesPerSec, 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 || v >= 100 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// formatDuration renders an elapsed time as MM:SS or H:MM:SS.
func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int64(d / time.Second)
	h, m, sec := s/3600, (s%3600)/60, s%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%02d:%02d", m, sec)
}

// connectedDuration parses Status.StartedAt (RFC3339). A malformed or empty
// timestamp yields false so the UI can omit the timer.
func connectedDuration(startedAt string, now time.Time) (time.Duration, bool) {
	if startedAt == "" {
		return 0, false
	}
	t, err := time.Parse(time.RFC3339, startedAt)
	if err != nil {
		return 0, false
	}
	if d := now.Sub(t); d > 0 {
		return d, true
	}
	return 0, true
}

// expiryTime normalizes the provider's expiry timestamp: some panels send
// unix seconds, others milliseconds.
func expiryTime(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	if v > 1e12 {
		return time.UnixMilli(v).Local()
	}
	return time.Unix(v, 0).Local()
}

func (m *tuiModel) currentTime() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// subscriptionFor picks the subscription whose traffic and expiry describe
// the current context: the connected server, otherwise the highlighted one.
// With a single subscription and no explicit link it still applies.
func (m *tuiModel) subscriptionFor() *incydb.Subscription {
	if len(m.subs) == 0 {
		return nil
	}
	id := ""
	if m.connected != nil {
		for _, s := range m.servers {
			if s.ID == m.connected.ServerID {
				id = s.Subscription
				break
			}
		}
	} else if fi, ok := m.selected(); ok {
		id = m.servers[fi].Subscription
	}
	if id != "" {
		for i := range m.subs {
			if m.subs[i].ID == id {
				return &m.subs[i]
			}
		}
	}
	if len(m.subs) == 1 {
		return &m.subs[0]
	}
	return nil
}

type quota struct {
	traffic, expiry string
	used, total     int64
	warn            bool
}

func (m *tuiModel) quota() quota {
	s := m.subscriptionFor()
	if s == nil {
		return quota{}
	}
	q := quota{used: s.Upload + s.Download, total: s.Total}
	switch {
	case s.Total > 0:
		pct := float64(q.used) / float64(s.Total) * 100
		q.traffic = fmt.Sprintf(m.tr("Трафик %s / %s (%.0f%%)", "Traffic %s / %s (%.0f%%)"), formatBytes(q.used), formatBytes(s.Total), pct)
		q.warn = q.used >= s.Total
	case q.used > 0:
		q.traffic = m.tr("Трафик ", "Traffic ") + formatBytes(q.used)
	}
	if s.Expire > 0 {
		now := m.currentTime()
		exp := expiryTime(s.Expire)
		left := exp.Sub(now)
		if left <= 0 {
			q.expiry = m.tr("срок истёк ", "expired ") + exp.Format("02.01.2006")
			q.warn = true
		} else {
			date := m.tr("до ", "until ") + exp.Format("02.01.2006")
			if days := int(left / (24 * time.Hour)); days > 0 {
				date += fmt.Sprintf(m.tr(" (%d дн.)", " (%dd)"), days)
			}
			q.expiry = date
		}
	}
	return q
}

func (q quota) text() string {
	if q.traffic != "" && q.expiry != "" {
		return q.traffic + " · " + q.expiry
	}
	return q.traffic + q.expiry
}

func (m *tuiModel) quotaInfo() (string, bool) {
	q := m.quota()
	return q.text(), q.warn
}

// Each column in the two miniature graphs represents one sampling interval.
type rateSeries [20]float64

func (s *rateSeries) push(v float64) {
	copy(s[:], s[1:])
	s[len(s)-1] = v
}

func (m *tuiModel) resetSpeed() {
	m.speedOK, m.prevBytes = false, false
	m.speedIn, m.speedOut = 0, 0
	m.rxHistory, m.txHistory = rateSeries{}, rateSeries{}
}

// A server switch can complete between samples without an offline tick.
func (m *tuiModel) updateConnection(st *bridge.Status) bool {
	prev := m.connected
	m.connected = st
	changed := (prev == nil) != (st == nil)
	if prev != nil && st != nil {
		changed = prev.ServerID != st.ServerID || prev.Mode != st.Mode || prev.PID != st.PID ||
			prev.StartedAt != st.StartedAt || prev.Token != st.Token
	}
	if changed {
		m.resetSpeed()
	}
	return changed
}

// sampleSpeed refreshes the tunnel rates from the adapter's byte counters.
// It reports whether the TUI should repaint: while connected it returns true
// on every tick so the speed and uptime stay live.
func (m *tuiModel) sampleSpeed() bool {
	if m.connected == nil || !strings.EqualFold(m.connected.Mode, "tun") {
		m.resetSpeed()
		return m.connected != nil
	}
	fn := m.bytesOf
	if fn == nil {
		fn = bridge.InterfaceBytes
	}
	rx, tx, ok := fn(bridge.TUNName)
	now := m.currentTime()
	if !ok {
		m.resetSpeed()
		return true
	}
	if m.prevBytes && now.After(m.speedAt) && rx >= m.speedPrevIn && tx >= m.speedPrevOut {
		dt := now.Sub(m.speedAt).Seconds()
		m.speedIn = float64(rx-m.speedPrevIn) / dt
		m.speedOut = float64(tx-m.speedPrevOut) / dt
		m.rxHistory.push(m.speedIn)
		m.txHistory.push(m.speedOut)
	} else {
		// First reading, or the adapter was recreated.
		m.resetSpeed()
	}
	m.speedOK = true
	m.speedPrevIn, m.speedPrevOut = rx, tx
	m.speedAt, m.prevBytes = now, true
	return true
}

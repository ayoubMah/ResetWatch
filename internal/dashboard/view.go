package dashboard

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"resetwatch/internal/codex"
	"resetwatch/internal/local"
	"resetwatch/internal/report"
)

const (
	accent = "1;38;5;81"
	dim    = "38;5;245"
	good   = "38;5;114"
	alert  = "38;5;215"
)

func (m model) paint(style, text string) string {
	if !m.color {
		return text
	}
	return "\x1b[" + style + "m" + text + "\x1b[0m"
}

type deadlineRow struct {
	provider, title, detail string
	expiry                  time.Time
	cached                  bool
}

func (d loaded) deadlines() []deadlineRow {
	var rows []deadlineRow
	if d.config.Codex {
		grants, cached := d.snapshot.Grants, false
		if d.codexErr != nil || d.snapshot.Available == nil {
			grants, cached = d.cached, true
		}
		for _, grant := range grants {
			if grant.Expires.IsZero() || grant.Expires.After(d.at) {
				rows = append(rows, deadlineRow{"Codex", report.Title(grant), report.Coverage(grant), grant.Expires, cached})
			}
		}
	}
	if d.config.Claude && !d.config.ClaudeExpiry.IsZero() && d.config.ClaudeExpiry.After(d.at) {
		rows = append(rows, deadlineRow{"Claude", "Manual reset", report.ClaudeUsage, d.config.ClaudeExpiry, false})
	}
	slices.SortStableFunc(rows, func(a, b deadlineRow) int {
		if a.expiry.IsZero() && !b.expiry.IsZero() {
			return 1
		}
		if !a.expiry.IsZero() && b.expiry.IsZero() {
			return -1
		}
		return a.expiry.Compare(b.expiry)
	})
	return rows
}

func remaining(duration time.Duration) string {
	switch {
	case duration >= 24*time.Hour:
		return fmt.Sprintf("%dd %dh left", int(duration.Hours())/24, int(duration.Hours())%24)
	case duration >= time.Hour:
		return fmt.Sprintf("%dh %dm left", int(duration.Hours()), int(duration.Minutes())%60)
	case duration >= time.Minute:
		return fmt.Sprintf("%dm left", int(duration.Minutes()))
	default:
		return fmt.Sprintf("%ds left", max(1, int(duration.Round(time.Second).Seconds())))
	}
}

func (m model) deadlineLines() []string {
	d := m.data
	lines := []string{m.paint(accent, "NEXT DEADLINE")}
	rows := d.deadlines()
	if len(rows) == 0 || rows[0].expiry.IsZero() {
		lines = append(lines, "  No upcoming expiry reported. Press s to try a sample.")
	} else {
		next := rows[0]
		left := next.expiry.Sub(d.at)
		style := good
		if left <= 30*time.Minute {
			style = alert
		}
		label := next.provider
		if next.cached {
			label += " · Last seen"
		}
		lines = append(lines, "  "+label+"   "+m.paint(style, remaining(left)), "  "+next.title,
			"  "+report.Time(next.expiry), "  "+next.detail)
		rows = rows[1:]
	}
	lines = append(lines, "", m.paint(accent, "PROVIDERS"))
	codexLabel, claudeLabel := "  "+m.providerBadge("Codex")+"   ", "  "+m.providerBadge("Claude")+"  "
	switch {
	case !d.config.Codex:
		lines = append(lines, codexLabel+"Disabled · c connect and enable")
	case errors.Is(d.codexErr, codex.ErrSignedOut):
		lines = append(lines, codexLabel+"Signed out · c sign in with ChatGPT")
	case d.codexErr != nil:
		lines = append(lines, codexLabel+d.codexErr.Error())
		if !d.checkedAt.IsZero() {
			lines = append(lines, "           Last checked "+report.Time(d.checkedAt))
		}
	case d.snapshot.Available == nil:
		lines = append(lines, codexLabel+"Signed in · Reset count unavailable")
	default:
		lines = append(lines, codexLabel+fmt.Sprintf("Signed in · %d banked", *d.snapshot.Available))
		if *d.snapshot.Available > len(d.snapshot.Grants) {
			lines = append(lines, "           Details unavailable for some resets.")
		}
	}
	if d.config.Codex && d.config.AutoRedeemCodex {
		lines = append(lines, "               Auto-redeem in the final 60 seconds · 3 Settings")
	}
	switch {
	case !d.config.Claude:
		lines = append(lines, claudeLabel+"Disabled · l open Usage and add a deadline")
	case d.config.ClaudeExpiry.IsZero():
		lines = append(lines, claudeLabel+"No manual deadline · l open Usage")
	case !d.config.ClaudeExpiry.After(d.at):
		lines = append(lines, claudeLabel+"Deadline passed · "+report.Time(d.config.ClaudeExpiry), "               "+report.ClaudeUsage)
	default:
		lines = append(lines, claudeLabel+"Manual reminder · l open Usage")
	}
	if text := d.recentRedemption(); text != "" {
		lines = append(lines, "", m.paint(good, text))
	}
	if len(rows) > 0 {
		lines = append(lines, "", m.paint(accent, "OTHER RESETS"))
		for _, row := range rows {
			meta := "No expiry reported"
			if !row.expiry.IsZero() {
				meta = remaining(row.expiry.Sub(d.at)) + " · " + report.Time(row.expiry)
			}
			if row.cached {
				meta += " · Last seen"
			}
			lines = append(lines, "  "+row.provider+" · "+row.title, "  "+meta, "  "+row.detail)
		}
	}
	return lines
}

func (d loaded) recentRedemption() string {
	for i := len(d.history) - 1; i >= 0; i-- {
		action := d.history[i]
		age := d.at.Sub(action.At)
		if action.Kind != local.CodexRedemptionVerified || age < 0 || age > time.Minute {
			continue
		}
		if spare := action.GrantExpiry.Sub(action.At); spare >= time.Minute {
			return "✓ Caught a Codex reset · " + strings.TrimSuffix(remaining(spare), " left") + " to spare"
		}
		return "✓ Caught a Codex reset"
	}
	return ""
}

func (m model) lines() []string {
	var lines []string
	switch {
	case !m.sampleExpiry.IsZero():
		lines = m.sampleLines()
	case !m.ready:
		lines = []string{"Loading providers and recent actions…"}
	case m.data.localErr != nil:
		lines = []string{m.paint(alert, m.data.localErr.Error())}
	case m.confirm == removeWatcherConfirmation:
		lines = []string{m.paint(alert, "Remove Windows reminders?"), "The sign-in task will stop and be removed."}
	case m.confirm == signOutConfirmation:
		lines = []string{m.paint(alert, "Sign out of Codex?"),
			"This signs out the shared local Codex CLI.",
			"ResetWatch will turn off Codex tracking and auto-redemption.",
			"Press c to reconnect later."}
	case m.editing:
		lines = []string{m.paint(accent, "CLAUDE DEADLINE"), "Enter the expiry shown on the Claude Usage page.",
			report.ClaudeUsage, "Example  2026-12-15T20:00:00+01:00", "", "  > " + m.draft + m.paint(accent, "▏")}
	case m.setup:
		lines = m.setupLines()
	case m.page == settingsPage:
		lines = []string{m.paint(accent, "SETTINGS")}
		for i, row := range m.settings() {
			line := "  " + row.name
			if row.value != "" {
				line += " · " + row.value
			}
			if i == m.selected {
				line = m.paint(accent, "> "+line[2:])
			}
			lines = append(lines, line)
		}
	case m.page == activityPage:
		lines = []string{m.paint(accent, "RECENT ACTIONS")}
		if len(m.data.history)+len(m.sessionActions) == 0 {
			lines = append(lines, "  No watcher actions yet.")
		}
		actions := append(slices.Clone(m.data.history), m.sessionActions...)
		slices.SortStableFunc(actions, func(a, b local.Action) int { return b.At.Compare(a.At) })
		for _, action := range actions {
			lines = append(lines, "", "  "+m.paint(dim, report.Time(action.At))+"  "+action.Provider, "  "+action.Text)
		}
	default:
		lines = m.deadlineLines()
	}
	if m.width > 0 {
		lines = strings.Split(ansi.Wrap(strings.Join(lines, "\n"), m.width, ""), "\n")
	}
	return lines
}

func (m model) viewportHeight() int {
	rows := m.height - 5
	if m.flash != "" {
		rows--
	}
	return max(1, rows)
}

func (m model) maxOffset(lines []string) int {
	return max(0, len(lines)-m.viewportHeight())
}

func (m model) View() tea.View {
	status := "Windows watcher off · w set up"
	style := dim
	switch {
	case !m.sampleExpiry.IsZero():
		status, style = "Sample mode", alert
	case m.setup:
		status = "First run"
	case !m.windows:
		status = "Watch deadlines with resetwatch run"
	case !m.ready || m.data.reminderErr != nil:
		status = "Desktop reminders status unavailable"
	case m.data.reminderRunning:
		status, style = "Windows watcher running", good
	}
	heading := m.paint(accent, "ResetWatch") + "   " + m.paint(style, status)
	tabs := make([]string, 0, pageCount)
	for i, label := range []string{"1 Overview", "2 Activity", "3 Settings"} {
		if page(i) == m.page {
			tabs = append(tabs, m.paint(accent, "["+label+"]"))
		} else {
			tabs = append(tabs, " "+label+" ")
		}
	}
	if !m.sampleExpiry.IsZero() {
		tabs = []string{"Example deadline"}
	} else if m.setup {
		tabs = []string{"Setup"}
	}
	rule := m.paint(dim, strings.Repeat("─", max(1, min(m.width, 72))))
	lines := m.lines()
	if m.height > 0 {
		start := min(m.offset, m.maxOffset(lines))
		if m.page == settingsPage && !m.editing && m.confirm == noConfirmation {
			for i, line := range lines {
				if strings.HasPrefix(ansi.Strip(line), "> ") {
					start = max(0, i-m.viewportHeight()+1)
					break
				}
			}
		}
		lines = lines[start:min(len(lines), start+m.viewportHeight())]
	}
	footer := "Tab view   ↑↓ scroll   r refresh   q quit"
	if m.page == deadlinesPage {
		footer = "c Codex   l Claude Usage   s sample   t test   ↑↓ scroll   Tab view   q quit"
		if !m.windows {
			footer = "c Codex   l Claude Usage   s sample   Tab view   q quit"
		}
	}
	switch {
	case !m.sampleExpiry.IsZero():
		footer = "s leave sample   q quit"
		if m.windows {
			footer = "t test alert   " + footer
		}
	case m.confirm == removeWatcherConfirmation:
		footer = "Enter remove   Esc cancel"
	case m.confirm == signOutConfirmation:
		footer = "Enter sign out   Esc cancel"
	case m.editing:
		footer = "Enter save   Ctrl+U clear   Esc cancel"
	case m.setup:
		footer = "Enter save   a toggle auto   s sample   Esc skip"
		if m.setupAuto && m.codexConnected() {
			footer = "Enter enable auto (60s)   a off   Esc skip"
		}
	case m.page == settingsPage:
		footer = "Tab switch   ↑↓ select   Enter apply   q quit"
	}
	if m.busy && m.ready && !m.editing && m.confirm == noConfirmation {
		footer = "Refreshing…   " + footer
	}
	content := append([]string{heading, strings.Join(tabs, " "), rule}, lines...)
	if m.flash != "" {
		style := good
		if m.flashError {
			style = alert
		}
		content = append(content, m.paint(style, m.flash))
	}
	content = append(content, "", m.paint(dim, footer))
	if m.width > 0 {
		for i, line := range content {
			content[i] = ansi.Truncate(line, m.width, "…")
		}
	}
	view := tea.NewView(strings.Join(content, "\n"))
	view.AltScreen, view.WindowTitle = true, "ResetWatch"
	return view
}

package dashboard

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"resetwatch/internal/report"
)

const sampleLength = 2 * time.Minute

type sampleTick struct {
	at, expiry time.Time
}

func nextSampleTick(expiry time.Time) tea.Cmd {
	return tea.Tick(time.Second, func(at time.Time) tea.Msg { return sampleTick{at, expiry} })
}

func (m model) startSample() (model, tea.Cmd) {
	if m.saving {
		return m, nil
	}
	m.sampleTime = time.Now()
	m.sampleExpiry = m.sampleTime.Add(sampleLength)
	m.flash, m.flashError, m.offset = "", false, 0
	return m, nextSampleTick(m.sampleExpiry)
}

func (m model) sampleKey(key string) (model, tea.Cmd) {
	switch key {
	case "s", "esc":
		m.sampleExpiry = time.Time{}
		m.flash, m.flashError = "", false
		m.selectPage(deadlinesPage)
		return m.refresh()
	case "t":
		return m.sendTestAlert()
	case "q":
		return m, tea.Quit
	default:
		return m, nil
	}
}

func (m model) sampleLines() []string {
	left := max(0, int((m.sampleExpiry.Sub(m.sampleTime)+time.Second-1)/time.Second))
	var status string
	if left == 0 {
		status = "Sample expired · s leave the sample, then s starts a fresh one"
	} else {
		const size = 14
		whole := int(sampleLength / time.Second)
		filled := min(size, left*size/whole)
		bar := strings.Repeat("█", filled) + strings.Repeat("░", size-filled)
		status = fmt.Sprintf("%d:%02d left  %s", left/60, left%60, bar)
	}
	lines := []string{
		m.paint(alert, "SAMPLE · Example data"), "",
		m.paint(accent, "NEXT DEADLINE"), "  Codex · Full reset (Weekly + 5 hr)",
		"  " + status, "  " + report.Time(m.sampleExpiry), "",
		"  Try the countdown and a test alert before setting up reminders.",
	}
	return lines
}

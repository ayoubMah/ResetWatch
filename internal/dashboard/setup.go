package dashboard

import (
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"resetwatch/internal/codex"
	"resetwatch/internal/local"
	"resetwatch/internal/report"
)

func (m model) codexConnected() bool {
	return m.ready && m.data.localErr == nil && m.data.config.Codex && m.data.codexErr == nil
}

func (m model) setupKey(key string) (model, tea.Cmd) {
	switch key {
	case "q":
		return m, tea.Quit
	case "esc":
		if !m.saving {
			m.setup, m.offset, m.flash, m.flashError = false, 0, "", false
		}
	case "c":
		return m.connectCodex()
	case "l":
		return m.openClaude()
	case "s":
		return m.startSample()
	case "r":
		return m.refresh()
	case "up", "k", "down", "j":
		m.move(key)
	case "a", "space":
		if !m.saving {
			m.setupAuto = !m.setupAuto
		}
	case "enter":
		return m.saveSetup()
	}
	return m, nil
}

func (m model) saveSetup() (model, tea.Cmd) {
	if m.saving || m.busy {
		return m, nil
	}
	if m.data.localErr != nil {
		m.flash, m.flashError = m.data.localErr.Error(), true
		return m, nil
	}
	connected := m.codexConnected()
	claudeExpiry := m.setupClaude
	claudeEnabled := claudeExpiry.After(time.Now())
	if !connected && !claudeEnabled {
		m.flash, m.flashError = "Connect Codex or enter a future Claude deadline first.", true
		return m, nil
	}
	cfg := local.Config{
		Codex: m.data.config.Codex && !errors.Is(m.data.codexErr, codex.ErrSignedOut) &&
			!errors.Is(m.data.codexErr, codex.ErrCLIMissing),
		Claude: claudeEnabled, AutoRedeemCodex: connected && m.setupAuto,
	}
	if claudeEnabled {
		cfg.ClaudeExpiry = claudeExpiry
	}
	m.saving, m.flash, m.flashError = true, "Saving setup…", false
	return m, func() tea.Msg {
		if err := m.ctx.Err(); err != nil {
			return actionResult{err: err}
		}
		if err := m.store.CreateProfile(cfg); err != nil {
			return actionResult{err: err}
		}
		result := actionResult{setupSaved: true, refresh: true, text: "Setup saved. Start resetwatch run to watch deadlines."}
		if m.windows {
			if _, err := m.manageWatcher(m.ctx, "install", string(m.store)); err != nil {
				result.err = fmt.Errorf("setup saved. Windows watcher could not start: %w", err)
			} else {
				result.text = "Setup saved. The Windows watcher runs with this window closed."
			}
		}
		return result
	}
}

func (m model) providerBadge(provider string) string {
	if provider == "Codex" {
		return m.paint(accent, "[CX]") + " Codex"
	}
	return m.paint(alert, "[CL]") + " Claude"
}

func (m model) setupLines() []string {
	codexStatus := "Sign in with ChatGPT in your browser."
	if m.codexConnected() {
		codexStatus = "Signed in · Reset count unavailable"
		if count := m.data.snapshot.Available; count != nil {
			codexStatus = fmt.Sprintf("Signed in · %d banked", *count)
		}
	} else if m.data.codexErr != nil && !errors.Is(m.data.codexErr, codex.ErrSignedOut) {
		codexStatus = m.data.codexErr.Error()
	}
	claudeStatus := "Open Claude Usage and enter the reset expiry."
	if !m.setupClaude.IsZero() {
		claudeStatus = "Manual reminder · " + report.Time(m.setupClaude)
		if !m.setupClaude.After(m.data.at) {
			claudeStatus = "Deadline passed · Enter a future expiry"
		}
	}
	auto := m.paint(dim, "[ ] OFF")
	if m.setupAuto {
		auto = m.paint(good, "[x] ON")
		if !m.codexConnected() {
			auto += " after Codex sign-in"
		}
	}
	save := "Enter saves your choices. Run resetwatch run to watch deadlines."
	if m.windows {
		save = "Enter saves your choices and starts the Windows watcher."
	}
	lines := []string{
		m.paint(accent, "Set up your reset watch"),
		"Track free resets and see how much time you have left.",
		"",
		"  c   " + m.providerBadge("Codex"),
		"      " + codexStatus,
		"  l   " + m.providerBadge("Claude"),
		"      " + claudeStatus,
		"",
		"  a   " + auto + "  Automatically use free Codex resets",
		"      Attempts start in the final 60 seconds.",
		"      Codex must have an eligible usage window.",
		"",
		save,
	}
	if m.codexConnected() {
		for _, row := range m.data.deadlines() {
			if row.provider == "Codex" && !row.expiry.IsZero() {
				lines = append(lines, "", m.paint(good, remaining(row.expiry.Sub(m.data.at)))+" · "+row.title,
					"Expires "+report.Time(row.expiry))
				break
			}
		}
	}
	return lines
}

package dashboard

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"resetwatch/internal/local"
	"resetwatch/internal/notice"
	"resetwatch/internal/report"
)

func (m model) connectCodex() (model, tea.Cmd) {
	if m.busy {
		m.flash, m.flashError = "Refreshing providers. Press c again when it finishes.", false
		return m, nil
	}
	if m.saving {
		return m, nil
	}
	if m.data.localErr != nil {
		m.flash, m.flashError = m.data.localErr.Error(), true
		return m, nil
	}
	if m.ready && m.data.config.Codex && m.data.codexErr == nil {
		m.flash, m.flashError = "Codex is already signed in.", false
		return m, nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelSignIn = cancel
	m.saving, m.flash, m.flashError = true, "Sign in with ChatGPT in your browser. Esc cancels.", false
	enabled := m.data.config.Codex
	return m, func() tea.Msg {
		if err := m.signIn(ctx, m.openPage); err != nil {
			if errors.Is(err, context.Canceled) {
				return actionResult{text: "Codex sign-in canceled."}
			}
			if errors.Is(err, context.DeadlineExceeded) {
				return actionResult{err: errors.New("Codex sign-in timed out. Press c to try again")}
			}
			return actionResult{err: err}
		}
		if !enabled {
			if err := m.store.Configure(func(cfg *local.Config) { cfg.Codex = true }); err != nil {
				return actionResult{err: err, codexAuthChanged: true}
			}
		}
		return actionResult{text: "Codex signed in. Checking for resets…", refresh: true, codexAuthChanged: true}
	}
}

func (m model) disconnectCodex() (model, tea.Cmd) {
	m.saving, m.flash, m.flashError = true, "Signing out of Codex…", false
	return m, func() tea.Msg {
		if err := m.ctx.Err(); err != nil {
			return actionResult{err: err}
		}
		if err := m.store.Configure(func(cfg *local.Config) {
			cfg.Codex, cfg.AutoRedeemCodex = false, false
		}); err != nil {
			return actionResult{err: fmt.Errorf("could not turn off Codex tracking: %w", err)}
		}
		result := actionResult{
			refresh: true, codexAuthChanged: true, codexTrackingStopped: true,
		}
		ctx, cancel := context.WithTimeout(m.ctx, 45*time.Second)
		defer cancel()
		unlock, err := m.store.LockCodexAction(ctx)
		if err == nil {
			defer unlock()
			err = m.signOut(ctx)
		}
		if err != nil {
			result.err = fmt.Errorf("Codex tracking is off. Sign-out could not be confirmed: %w", err)
		} else {
			result.text = "Signed out of Codex. Press c to sign in again."
		}
		return result
	}
}

func (m model) openClaude() (model, tea.Cmd) {
	if m.busy {
		m.flash, m.flashError = "Refreshing providers. Press l again when it finishes.", false
		return m, nil
	}
	if m.saving || !m.ready {
		return m, nil
	}
	if m.data.localErr != nil {
		m.flash, m.flashError = m.data.localErr.Error(), true
		return m, nil
	}
	m.saving, m.flash, m.flashError = true, "Opening Claude Usage…", false
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
		defer cancel()
		return actionResult{
			text: "Return here after checking Claude Usage.",
			err:  m.openPage(ctx, report.ClaudeUsage), editExpiry: true,
		}
	}
}

func (m model) sendTestAlert() (model, tea.Cmd) {
	if m.saving {
		return m, nil
	}
	if !m.windows {
		m.flash, m.flashError = "Desktop alerts are available on Windows.", false
		return m, nil
	}
	m.saving, m.flash, m.flashError = true, "Sending a test alert…", false
	message := notice.Message{Title: "Test notification", Body: "This device received a ResetWatch test alert."}
	history := "Test alert sent."
	if !m.sampleExpiry.IsZero() {
		message.Body = "SAMPLE · Reset countdown"
		message.Detail = "Sample expiry " + report.Time(m.sampleExpiry)
		history = "Sample test alert sent."
	}
	return m, func() tea.Msg {
		return actionResult{text: history, err: m.notify(m.ctx, message), testAlert: true}
	}
}

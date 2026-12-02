package dashboard

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"resetwatch/internal/desktop"
	"resetwatch/internal/local"
	"resetwatch/internal/report"
)

type setting int

const (
	codexSetting setting = iota
	claudeSetting
	expirySetting
	clearSetting
	startSetting
	stopSetting
	testSetting
	autoSetting
	signOutSetting
)

type confirmation int

const (
	noConfirmation confirmation = iota
	removeWatcherConfirmation
	signOutConfirmation
)

type settingRow struct {
	id          setting
	name, value string
}

type actionResult struct {
	text                 string
	err                  error
	refresh              bool
	editExpiry           bool
	testAlert            bool
	codexAuthChanged     bool
	codexTrackingStopped bool
	setupSaved           bool
}

func (m model) settings() []settingRow {
	state := func(on bool) string {
		if on {
			return "Enabled"
		}
		return "Disabled"
	}
	expiry := "Set date and time"
	if !m.data.config.ClaudeExpiry.IsZero() {
		expiry = report.Time(m.data.config.ClaudeExpiry)
	}
	rows := []settingRow{
		{codexSetting, "Codex", state(m.data.config.Codex)},
		{claudeSetting, "Claude", state(m.data.config.Claude)},
		{expirySetting, "Claude deadline", expiry},
		{clearSetting, "Clear Claude deadline", ""},
	}
	if m.windows {
		rows = append(rows,
			settingRow{startSetting, "Install or refresh Windows watcher", "Start now and at sign-in"},
			settingRow{stopSetting, "Remove Windows watcher", "Stop the sign-in task"},
			settingRow{testSetting, "Send a test notification", ""},
		)
	}
	rows = append(rows,
		settingRow{autoSetting, "Auto-redeem free Codex resets", state(m.data.config.AutoRedeemCodex) + " · final minute"},
		settingRow{signOutSetting, "Sign out of Codex", "Shared Codex CLI sign-in"},
	)
	return rows
}

func (m model) chooseSetting() (model, tea.Cmd) {
	m.flash, m.flashError = "", false
	if m.data.localErr != nil {
		m.flash, m.flashError = m.data.localErr.Error(), true
		return m, nil
	}
	switch m.settings()[m.selected].id {
	case codexSetting:
		return m.configure("Codex preference saved.", func(cfg *local.Config) { cfg.Codex = !cfg.Codex })
	case claudeSetting:
		return m.configure("Claude preference saved.", func(cfg *local.Config) { cfg.Claude = !cfg.Claude })
	case expirySetting:
		m.beginExpiry()
	case clearSetting:
		return m.configure("Claude deadline cleared.", func(cfg *local.Config) { cfg.ClaudeExpiry = time.Time{} })
	case startSetting:
		return m.changeWatcher("install", "Starting Windows reminders…")
	case stopSetting:
		m.confirm = removeWatcherConfirmation
	case testSetting:
		return m.sendTestAlert()
	case autoSetting:
		if !m.data.config.AutoRedeemCodex && !m.codexConnected() {
			m.flash, m.flashError = "Connect Codex with c before enabling automatic redemption.", true
			return m, nil
		}
		return m.configure("Codex auto-redemption preference saved.", func(cfg *local.Config) {
			cfg.AutoRedeemCodex = !cfg.AutoRedeemCodex
		})
	case signOutSetting:
		m.confirm = signOutConfirmation
	}
	return m, nil
}

func (m *model) beginExpiry() {
	m.editing, m.draft = true, ""
	expiry := m.data.config.ClaudeExpiry
	if m.setup {
		expiry = m.setupClaude
	}
	if !expiry.IsZero() {
		m.draft = expiry.Local().Format(time.RFC3339)
	}
}

func (m model) changeWatcher(operation, status string) (model, tea.Cmd) {
	m.saving, m.flash, m.flashError = true, status, false
	return m, func() tea.Msg {
		task, err := desktop.Watch(m.ctx, operation, string(m.store))
		text := task.String()
		if operation == "uninstall" {
			text = "Windows sign-in watcher removed."
		}
		return actionResult{text: text, err: err, refresh: true}
	}
}

func (m model) confirmAction(key string) (model, tea.Cmd) {
	switch key {
	case "enter":
		action := m.confirm
		m.confirm = noConfirmation
		if m.busy || m.saving {
			m.flash = "An action is in progress. Try again in a moment."
			return m, nil
		}
		if action == signOutConfirmation {
			return m.disconnectCodex()
		}
		return m.changeWatcher("uninstall", "Removing the Windows sign-in watcher…")
	case "esc":
		m.confirm = noConfirmation
	}
	return m, nil
}

func (m model) configure(text string, change func(*local.Config)) (model, tea.Cmd) {
	m.saving, m.flash, m.flashError = true, "Saving settings…", false
	return m, func() tea.Msg {
		if err := m.ctx.Err(); err != nil {
			return actionResult{err: err}
		}
		return actionResult{text: text, err: m.store.Configure(change), refresh: true}
	}
}

func (m model) editExpiry(key tea.KeyPressMsg) (model, tea.Cmd) {
	switch key.String() {
	case "esc":
		m.editing, m.flash, m.flashError = false, "", false
	case "ctrl+u":
		m.draft = ""
	case "backspace":
		if len(m.draft) > 0 {
			m.draft = m.draft[:len(m.draft)-1]
		}
	case "enter":
		deadline, err := local.ParseExpiry(m.draft)
		if err != nil {
			m.flash, m.flashError = err.Error(), true
			return m, nil
		}
		if m.busy {
			m.flash = "Refresh in progress. Try again in a moment."
			return m, nil
		}
		m.editing = false
		if m.setup {
			m.setupClaude = deadline
			m.flash, m.flashError = "Claude deadline ready. Save setup to start tracking it.", false
			return m, nil
		}
		return m.configure("Claude deadline saved.", func(cfg *local.Config) {
			cfg.Claude, cfg.ClaudeExpiry = true, deadline
		})
	default:
		m.appendExpiry(key.Text)
	}
	return m, nil
}

func (m *model) appendExpiry(text string) {
	text = strings.TrimSpace(text)
	if len(m.draft)+len(text) > 40 || strings.ContainsFunc(text, func(r rune) bool {
		return !strings.ContainsRune("0123456789TZ+:-.", r)
	}) {
		m.flash, m.flashError = "Use a date, time, and UTC offset in RFC3339 format.", true
		return
	}
	m.draft += text
	m.flash, m.flashError = "", false
}

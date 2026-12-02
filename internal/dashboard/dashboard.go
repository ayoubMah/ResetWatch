// Package dashboard is the interactive Bubble Tea interface.
package dashboard

import (
	"context"
	"errors"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"resetwatch/internal/browser"
	"resetwatch/internal/codex"
	"resetwatch/internal/desktop"
	"resetwatch/internal/local"
	"resetwatch/internal/notice"
	"resetwatch/internal/report"
	"resetwatch/internal/reset"
)

type model struct {
	ctx                 context.Context
	store               local.Store
	load                tea.Cmd
	data                loaded
	busy, ready, saving bool
	width, height       int
	offset, selected    int
	page                page
	editing             bool
	confirm             confirmation
	draft, flash        string
	flashError          bool
	windows             bool
	color               bool
	sampleExpiry        time.Time
	sampleTime          time.Time
	sessionActions      []local.Action
	openPage            func(context.Context, string) error
	signIn              func(context.Context, func(context.Context, string) error) error
	signOut             func(context.Context) error
	notify              func(context.Context, notice.Message) error
	manageWatcher       func(context.Context, string, string) (desktop.Task, error)
	cancelSignIn        context.CancelFunc
	quitting            bool
	ignoreWatcherCache  bool
	setup               bool
	setupAuto           bool
	setupClaude         time.Time
}

type loaded struct {
	config          local.Config
	hasProfile      bool
	snapshot        reset.Snapshot
	history         []local.Action
	cached          []reset.Grant
	finished        map[string]bool
	reminderRunning bool
	reminderErr     error
	codexErr        error
	localErr        error
	at              time.Time
	checkedAt       time.Time
}

type page int

const (
	deadlinesPage page = iota
	activityPage
	settingsPage
	pageCount
)

type refreshTick struct{}
type clockTick time.Time

func Run(ctx context.Context, store local.Store, open reset.Open) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := model{
		ctx: ctx, store: store, busy: true, load: load(ctx, store, open),
		windows: desktop.Supported(), color: os.Getenv("NO_COLOR") == "",
		openPage: browser.Open, signIn: codex.SignIn, signOut: codex.SignOut,
		notify: desktop.Notify, manageWatcher: desktop.Watch,
	}
	_, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}

func load(ctx context.Context, store local.Store, open reset.Open) tea.Cmd {
	return func() tea.Msg {
		var data loaded
		var err error
		data.hasProfile, err = store.HasProfile()
		if err != nil {
			data.localErr = err
			return data
		}
		data.config, err = store.Config()
		if err != nil {
			data.localErr = err
			return data
		}
		state, err := store.State()
		if err != nil {
			data.localErr = err
		}
		data.history = state.History
		if desktop.Supported() {
			data.reminderRunning, data.reminderErr = store.InUse(local.ReminderLock)
		}
		if data.config.Codex {
			data.finished = make(map[string]bool)
			for id, entry := range state.Codex {
				if entry.Finished() {
					data.finished[id] = true
				}
			}
			data.snapshot, data.codexErr = report.Read(ctx, open)
			if data.codexErr == nil && data.snapshot.Available != nil {
				data.checkedAt = time.Now()
			} else if !errors.Is(data.codexErr, codex.ErrSignedOut) {
				data.checkedAt = state.CodexCheckedAt
				for _, entry := range state.Codex {
					if entry.Finished() || !state.SeenInLastCodexCheck(entry) {
						continue
					}
					data.cached = append(data.cached, entry.Grant)
				}
				report.Sort(data.cached)
			}
		}
		data.at = time.Now()
		return data
	}
}

func nextTick() tea.Cmd {
	return tea.Tick(30*time.Second, func(time.Time) tea.Msg { return refreshTick{} })
}

func nextClockTick() tea.Cmd {
	return tea.Tick(time.Second, func(at time.Time) tea.Msg { return clockTick(at) })
}

func (m model) Init() tea.Cmd { return tea.Batch(m.load, nextTick(), nextClockTick()) }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case loaded:
		if !m.ready && msg.localErr == nil && !msg.hasProfile {
			m.setup, m.setupAuto = true, true
		}
		if m.ignoreWatcherCache && (msg.codexErr != nil || msg.snapshot.Available == nil) {
			msg.checkedAt = time.Time{}
			msg.cached = nil
		}
		if msg.config.Codex && (msg.codexErr != nil || msg.snapshot.Available == nil) &&
			!errors.Is(msg.codexErr, codex.ErrSignedOut) && m.data.checkedAt.After(msg.checkedAt) {
			msg.checkedAt = m.data.checkedAt
			last := m.data.cached
			if m.data.codexErr == nil && m.data.snapshot.Available != nil {
				last = m.data.snapshot.Grants
			}
			msg.cached = make([]reset.Grant, 0, len(last))
			for _, grant := range last {
				if !msg.finished[grant.ID] {
					msg.cached = append(msg.cached, grant)
				}
			}
		}
		m.data, m.ready, m.busy = msg, true, false
	case actionResult:
		m.saving, m.flash, m.flashError = false, msg.text, msg.err != nil
		if msg.setupSaved {
			m.setup, m.offset = false, 0
		}
		if msg.codexAuthChanged {
			m.ignoreWatcherCache = true
			m.data.checkedAt = time.Time{}
			m.data.snapshot = reset.Snapshot{}
			m.data.cached = nil
		}
		if msg.codexTrackingStopped {
			m.data.config.Codex, m.data.config.AutoRedeemCodex = false, false
		}
		if m.cancelSignIn != nil {
			m.cancelSignIn()
			m.cancelSignIn = nil
		}
		if m.quitting {
			return m, tea.Quit
		}
		if msg.editExpiry {
			m.beginExpiry()
		}
		if msg.err != nil {
			m.flash = msg.err.Error()
		} else {
			if msg.testAlert {
				m.sessionActions = append(m.sessionActions, local.Action{
					At: time.Now(), Provider: "ResetWatch", Text: msg.text,
				})
				if len(m.sessionActions) > 8 {
					m.sessionActions = m.sessionActions[1:]
				}
			}
		}
		if msg.refresh {
			return m.refresh()
		}
	case sampleTick:
		if !m.sampleExpiry.IsZero() && msg.expiry.Equal(m.sampleExpiry) {
			m.sampleTime = msg.at
			if m.sampleTime.Before(m.sampleExpiry) {
				return m, nextSampleTick(m.sampleExpiry)
			}
		}
	case refreshTick:
		next, cmd := m.refresh()
		return next, tea.Batch(nextTick(), cmd)
	case clockTick:
		m.data.at = time.Time(msg)
		return m, nextClockTick()
	case tea.PasteMsg:
		if m.editing {
			m.appendExpiry(msg.Content)
		}
	case tea.KeyPressMsg:
		key := msg.String()
		if (key == "ctrl+c" || key == "q") && m.cancelSignIn != nil {
			m.quitting = true
			m.cancelSignIn()
			m.flash = "Canceling Codex sign-in…"
			return m, nil
		}
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if key == "esc" && m.cancelSignIn != nil {
			m.cancelSignIn()
			m.flash = "Canceling Codex sign-in…"
			return m, nil
		}
		if m.editing {
			return m.editExpiry(msg)
		}
		if m.confirm != noConfirmation {
			return m.confirmAction(key)
		}
		if !m.sampleExpiry.IsZero() {
			return m.sampleKey(key)
		}
		if m.setup {
			return m.setupKey(key)
		}
		switch key {
		case "q", "esc":
			return m, tea.Quit
		case "r":
			return m.refresh()
		case "s":
			return m.startSample()
		case "t":
			return m.sendTestAlert()
		case "c":
			return m.connectCodex()
		case "l":
			return m.openClaude()
		case "w":
			m.selectPage(settingsPage)
			if m.windows {
				m.selected = int(startSetting)
			}
		case "tab", "right":
			m.selectPage((m.page + 1) % pageCount)
		case "shift+tab", "left":
			m.selectPage((m.page + pageCount - 1) % pageCount)
		case "1":
			m.selectPage(deadlinesPage)
		case "2":
			m.selectPage(activityPage)
		case "3":
			m.selectPage(settingsPage)
		case "up", "k", "down", "j":
			m.move(key)
		case "enter":
			if m.page == settingsPage && m.ready && !m.busy && !m.saving {
				return m.chooseSetting()
			}
		}
	}
	return m, nil
}

func (m model) refresh() (model, tea.Cmd) {
	if m.busy || m.saving || !m.sampleExpiry.IsZero() {
		return m, nil
	}
	m.busy = true
	return m, m.load
}

func (m *model) selectPage(next page) {
	m.page, m.offset = next, 0
	if next == settingsPage {
		m.selected = 0
	}
}

func (m *model) move(key string) {
	delta := 1
	if key == "up" || key == "k" {
		delta = -1
	}
	if m.page == settingsPage {
		m.selected = max(0, min(len(m.settings())-1, m.selected+delta))
		return
	}
	m.offset = max(0, min(m.maxOffset(m.lines()), m.offset+delta))
}

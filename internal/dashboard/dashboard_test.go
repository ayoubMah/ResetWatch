package dashboard

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"resetwatch/internal/local"
	"resetwatch/internal/report"
	"resetwatch/internal/reset"
)

func TestDashboardShowsLocalActionsAndCachedDeadlines(t *testing.T) {
	store := local.Store(t.TempDir())
	expiry := time.Date(2090, 12, 12, 9, 0, 0, 0, time.UTC)
	if err := store.Configure(func(cfg *local.Config) {
		cfg.Claude, cfg.ClaudeExpiry = true, expiry
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(local.State{
		Codex:   map[string]local.Entry{"test": {Grant: reset.Grant{Kind: reset.CodexRateLimits, Expires: expiry}}},
		History: []local.Action{{At: expiry, Provider: "Claude", Text: "Reminder sent"}},
	}); err != nil {
		t.Fatal(err)
	}
	open := func(context.Context) (reset.Session, error) { return nil, errors.New("offline") }
	m := model{load: load(context.Background(), store, open), busy: true}
	if !strings.Contains(m.View().Content, "Loading") || m.Init() == nil {
		t.Fatal("initial dashboard missing")
	}
	updated, _ := m.Update(m.load())
	view := updated.View()
	for _, text := range []string{"NEXT DEADLINE", "[CX] Codex   offline", "Last seen", report.ClaudeUsage} {
		if !strings.Contains(view.Content, text) {
			t.Errorf("missing %q in %q", text, view.Content)
		}
	}
	updated, _ = updated.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	updated, _ = updated.Update(tea.KeyPressMsg{Code: 'j'})
	if updated.(model).offset != 1 {
		t.Fatal("dashboard did not scroll")
	}
	for _, line := range strings.Split(updated.View().Content, "\n") {
		if ansi.StringWidth(line) > 40 {
			t.Fatalf("dashboard overflowed: %q", line)
		}
	}
	updated, _ = updated.Update(tea.KeyPressMsg{Code: '2'})
	if !strings.Contains(updated.View().Content, "Reminder sent") {
		t.Fatal("watcher history is missing from Activity")
	}
	updated, cmd := updated.Update(tea.KeyPressMsg{Code: 'r'})
	if cmd == nil || !updated.(model).busy {
		t.Fatal("dashboard did not start refreshing")
	}
	if _, cmd := updated.Update(tea.KeyPressMsg{Code: 'q'}); cmd == nil {
		t.Fatal("dashboard did not quit")
	}
}

func TestSettingsSaveManualDeadlineAndToggleProvider(t *testing.T) {
	ctx := context.Background()
	store := local.Store(t.TempDir())
	open := func(context.Context) (reset.Session, error) { return nil, errors.New("offline") }
	m := model{ctx: ctx, store: store, load: load(ctx, store, open), ready: true}
	m.data = m.load().(loaded)
	updated, _ := m.Update(tea.KeyPressMsg{Code: '3'})
	updated, cmd := updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || !updated.(model).saving {
		t.Fatal("Codex toggle did not start")
	}
	updated, refresh := updated.Update(cmd())
	updated, _ = updated.Update(refresh())
	if updated.(model).data.config.Codex {
		t.Fatal("Codex toggle did not persist")
	}
	for range 2 {
		updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	updated, _ = updated.Update(tea.PasteMsg{Content: "2090-10-12T19:30:00"})
	updated, cmd = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || !updated.(model).editing || !updated.(model).flashError {
		t.Fatal("deadline without offset was accepted")
	}
	updated, _ = updated.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	updated, _ = updated.Update(tea.PasteMsg{Content: "2090-10-12T19:30:00+02:00"})
	updated, cmd = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || updated.(model).editing {
		t.Fatal("valid deadline did not start saving")
	}
	updated, refresh = updated.Update(cmd())
	updated, _ = updated.Update(refresh())
	cfg := updated.(model).data.config
	if !cfg.Claude || cfg.ClaudeExpiry.UTC().Format(time.RFC3339) != "2090-10-12T17:30:00Z" {
		t.Fatalf("deadline settings: %+v", cfg)
	}
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	updated, cmd = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	updated, refresh = updated.Update(cmd())
	updated, _ = updated.Update(refresh())
	if !updated.(model).data.config.ClaudeExpiry.IsZero() {
		t.Fatal("clear deadline did not persist")
	}
}

func TestSettingsRequireConfirmationBeforeRemovingWatcher(t *testing.T) {
	m := model{ready: true, page: settingsPage, windows: true, selected: 5}
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || updated.(model).confirm != removeWatcherConfirmation || !strings.Contains(updated.View().Content, "Enter remove") {
		t.Fatal("removal should wait for confirmation")
	}
	updated, cmd = updated.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if cmd != nil || updated.(model).confirm != noConfirmation {
		t.Fatal("escape did not cancel removal")
	}
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	updated, cmd = updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || !updated.(model).saving {
		t.Fatal("confirmed removal did not start")
	}
}

func TestNextDeadlineCanBeClaude(t *testing.T) {
	now := time.Date(2090, 4, 17, 7, 0, 0, 0, time.UTC)
	count := 2
	m := model{ready: true, color: true, windows: true, data: loaded{
		at: now, reminderRunning: true,
		config: local.Config{Codex: true, Claude: true, ClaudeExpiry: now.Add(25 * time.Minute)},
		snapshot: reset.Snapshot{Available: &count, Grants: []reset.Grant{
			{Title: "Does not expire"}, {Title: "Codex weekly reset", Expires: now.Add(48 * time.Hour)},
		}},
	}}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Claude   25m left") || !strings.Contains(view, "Windows watcher running") ||
		strings.Index(view, "Codex weekly reset") >= strings.Index(view, "Does not expire") {
		t.Fatal(view)
	}
}

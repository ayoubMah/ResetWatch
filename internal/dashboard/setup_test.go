package dashboard

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"resetwatch/internal/codex"
	"resetwatch/internal/desktop"
	"resetwatch/internal/local"
	"resetwatch/internal/reset"
)

func TestFirstRunAppliesSelectionOnlyAfterSave(t *testing.T) {
	for _, tt := range []struct {
		name        string
		connect     bool
		useClaude   bool
		toggle      bool
		watcherFail bool
	}{
		{name: "connected defaults on", connect: true},
		{name: "connected opts out", connect: true, toggle: true},
		{name: "Claude only", useClaude: true},
		{name: "both, watcher failure", connect: true, useClaude: true, watcherFail: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := local.Store(t.TempDir())
			ctx := context.Background()
			starts := 0
			m := model{ctx: ctx, store: store, windows: true, width: 80, height: 24}
			m.manageWatcher = func(_ context.Context, operation, home string) (desktop.Task, error) {
				starts++
				cfg, err := store.Config()
				if err != nil || operation != "install" || home != string(store) ||
					cfg.Codex != tt.connect || cfg.Claude != tt.useClaude || cfg.AutoRedeemCodex != (tt.connect && !tt.toggle) {
					t.Fatalf("watcher invoked without saved consent, operation=%s home=%s config=%+v err=%v", operation, home, cfg, err)
				}
				if tt.watcherFail {
					return desktop.Task{}, errors.New("fixture watcher failed")
				}
				return desktop.Task{State: "Running"}, nil
			}
			now := time.Now()
			count := 1
			data := loaded{config: local.Config{Codex: true}, at: now, codexErr: codex.ErrSignedOut}
			if tt.connect {
				data.codexErr = nil
				data.snapshot = reset.Snapshot{Available: &count, Grants: []reset.Grant{{Title: "Weekly reset", Expires: now.Add(time.Hour)}}}
			}
			ui, _ := m.Update(data)
			view := ui.View().Content
			for _, text := range []string{"First run", "[CX] Codex", "[CL] Claude", "[x] ON", "final 60 seconds"} {
				if !strings.Contains(view, text) {
					t.Errorf("missing %q in %q", text, view)
				}
			}
			if tt.connect && !strings.Contains(view, "1 banked") {
				t.Fatal(view)
			}
			if tt.useClaude {
				edit := ui.(model)
				edit.beginExpiry()
				ui, _ = edit.Update(tea.PasteMsg{Content: now.Add(time.Hour).Format(time.RFC3339)})
				ui, _ = ui.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			}
			if tt.toggle {
				ui, _ = ui.Update(tea.KeyPressMsg{Code: 'a'})
			}
			if hasProfile, err := store.HasProfile(); starts != 0 || err != nil || hasProfile {
				t.Fatalf("setup saved before confirmation, watcher starts=%d profile=%t err=%v", starts, hasProfile, err)
			}
			ui, save := ui.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			if save == nil {
				t.Fatal(ui.View().Content)
			}
			result := save().(actionResult)
			if !result.setupSaved || (result.err != nil) != tt.watcherFail || starts != 1 {
				t.Fatalf("result=%+v watcher starts=%d", result, starts)
			}
			ui, _ = ui.Update(result)
			if ui.(model).setup {
				t.Fatal("setup stayed open after preferences were saved")
			}
		})
	}
}

func TestFirstRunSkipAndExistingProfile(t *testing.T) {
	m := model{ctx: context.Background(), store: local.Store(t.TempDir())}
	data := loaded{config: local.Config{Codex: true}, codexErr: codex.ErrSignedOut}
	ui, _ := m.Update(data)
	ui, cmd := ui.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil || !ui.(model).flashError {
		t.Fatal("setup accepted without any provider")
	}
	ui, _ = ui.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if ui.(model).setup {
		t.Fatal("Esc should show the dashboard")
	}
	if exists, err := m.store.HasProfile(); exists || err != nil {
		t.Fatalf("skipping setup wrote a profile, exists=%t err=%v", exists, err)
	}
	data.hasProfile = true
	ui, _ = m.Update(data)
	if ui.(model).setup || ui.(model).data.config.AutoRedeemCodex {
		t.Fatal("existing profile should retain its settings")
	}
}

func TestSetupPreservesCodexAfterTemporaryCheckFailure(t *testing.T) {
	store := local.Store(t.TempDir())
	m := model{ctx: context.Background(), store: store, ready: true, setup: true, setupAuto: true,
		setupClaude: time.Now().Add(time.Hour), data: loaded{config: local.Config{Codex: true}, codexErr: errors.New("offline")}}
	_, save := m.saveSetup()
	if save == nil {
		t.Fatal("could not save Claude deadline")
	}
	result := save().(actionResult)
	cfg, err := store.Config()
	if !result.setupSaved || result.err != nil || err != nil || !cfg.Codex || !cfg.Claude || cfg.AutoRedeemCodex {
		t.Fatalf("result=%+v config=%+v err=%v", result, cfg, err)
	}
}

func TestOpenSetupCannotOverwriteNewProfile(t *testing.T) {
	store := local.Store(t.TempDir())
	m := model{ctx: context.Background(), store: store, ready: true, setup: true, setupAuto: true,
		data: loaded{config: local.Config{Codex: true}}}
	if err := store.Configure(func(cfg *local.Config) { cfg.Claude = true }); err != nil {
		t.Fatal(err)
	}
	_, save := m.saveSetup()
	result := save().(actionResult)
	if result.err == nil {
		t.Fatal("setup overwrote an existing profile")
	}
	cfg, err := store.Config()
	if err != nil || !cfg.Claude || cfg.AutoRedeemCodex {
		t.Fatalf("config=%+v err=%v", cfg, err)
	}
}

package dashboard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"resetwatch/internal/codex"
	"resetwatch/internal/local"
	"resetwatch/internal/notice"
	"resetwatch/internal/report"
	"resetwatch/internal/reset"
)

func TestSampleCountdownAndAlertLeaveNoWatcherState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "unused")
	var messages []notice.Message
	m := model{
		ctx: t.Context(), store: local.Store(dir), ready: true, windows: true,
		width: 80, height: 24,
		notify: func(_ context.Context, message notice.Message) error {
			messages = append(messages, message)
			return nil
		},
	}
	view, tick := m.Update(tea.KeyPressMsg{Code: 's'})
	if tick == nil || !strings.Contains(view.View().Content, "SAMPLE") ||
		!strings.Contains(view.View().Content, "2:00 left") {
		t.Fatal(view.View().Content)
	}
	sample := view.(model)
	view, tick = view.Update(sampleTick{at: sample.sampleTime.Add(time.Second), expiry: sample.sampleExpiry})
	if tick == nil || !strings.Contains(view.View().Content, "1:59 left") {
		t.Fatal(view.View().Content)
	}
	if _, cmd := view.Update(tea.KeyPressMsg{Code: 'c'}); cmd != nil {
		t.Fatal("sample triggered live authentication")
	}
	view, cmd := view.Update(tea.KeyPressMsg{Code: 't'})
	view, _ = view.Update(cmd())
	view, _ = view.Update(tea.KeyPressMsg{Code: 's'})
	view, _ = view.Update(tea.KeyPressMsg{Code: '2'})
	if len(messages) != 1 || !strings.Contains(messages[0].Body, "SAMPLE") ||
		!strings.Contains(view.View().Content, "Sample test alert sent.") {
		t.Fatalf("message %+v, view %q", messages, view.View().Content)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("sample touched the watch directory: %v", err)
	}
}

func TestProviderShortcutsOpenOfficialFlows(t *testing.T) {
	var visits []string
	m := model{
		ctx: t.Context(), ready: true,
		data: loaded{config: local.Config{Codex: true}, codexErr: codex.ErrSignedOut},
		openPage: func(_ context.Context, target string) error {
			visits = append(visits, target)
			return nil
		},
		signIn: func(ctx context.Context, open func(context.Context, string) error) error {
			return open(ctx, "https://auth.openai.com/fixture")
		},
	}
	view, cmd := m.Update(tea.KeyPressMsg{Code: 'c'})
	if cmd == nil || view.(model).cancelSignIn == nil {
		t.Fatal("did not start a cancelable login")
	}
	result := cmd().(actionResult)
	if result.err != nil || !result.refresh {
		t.Fatalf("login result %+v", result)
	}
	view, cmd = m.Update(tea.KeyPressMsg{Code: 'l'})
	view, _ = view.Update(cmd())
	if len(visits) != 2 || visits[0] != "https://auth.openai.com/fixture" ||
		visits[1] != report.ClaudeUsage || !view.(model).editing {
		t.Fatalf("browser visits %v, editing %t", visits, view.(model).editing)
	}
}

func TestSignOutConfirmsAndKeepsAutoRedemptionOffOnReconnect(t *testing.T) {
	for _, wantErr := range []bool{false, true} {
		name := "signed out"
		if wantErr {
			name = "unconfirmed"
		}
		t.Run(name, func(t *testing.T) {
			store := local.Store(t.TempDir())
			expiry := time.Date(2090, 4, 17, 7, 0, 0, 0, time.UTC)
			config := local.Config{Codex: true, AutoRedeemCodex: true, Claude: true, ClaudeExpiry: expiry}
			if err := store.Configure(func(cfg *local.Config) { *cfg = config }); err != nil {
				t.Fatal(err)
			}
			logouts := 0
			m := model{ctx: t.Context(), store: store, ready: true, page: settingsPage,
				data:   loaded{config: config, checkedAt: expiry, cached: []reset.Grant{{Title: "Old account grant"}}},
				signIn: func(context.Context, func(context.Context, string) error) error { return nil },
				signOut: func(context.Context) error {
					logouts++
					cfg, err := store.Config()
					if err != nil || cfg.Codex || cfg.AutoRedeemCodex || !cfg.Claude || !cfg.ClaudeExpiry.Equal(expiry) {
						t.Fatalf("sign-out called with config=%+v err=%v", cfg, err)
					}
					if wantErr {
						return errors.New("fixture logout error")
					}
					return nil
				},
			}
			m.selected = len(m.settings()) - 1
			enter := tea.KeyPressMsg{Code: tea.KeyEnter}
			ui, cmd := m.Update(enter)
			if cmd != nil || !strings.Contains(ui.View().Content, "shared local Codex CLI") {
				t.Fatal("sign-out should require confirmation")
			}
			ui, cmd = ui.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			current, err := store.Config()
			if cmd != nil || logouts != 0 || err != nil || !current.AutoRedeemCodex || ui.(model).confirm != noConfirmation {
				t.Fatal("canceling sign-out changed the account or preference")
			}
			ui, _ = ui.Update(enter)
			ui, cmd = ui.Update(enter)
			result := cmd().(actionResult)
			if (result.err != nil) != wantErr || logouts != 1 || !result.refresh || (wantErr && result.text != "") {
				t.Fatalf("sign-out calls=%d result=%+v", logouts, result)
			}
			ui, _ = ui.Update(result)
			updated := ui.(model)
			if updated.data.config.AutoRedeemCodex || updated.data.config.Codex || len(updated.data.cached) != 0 {
				t.Fatalf("dashboard did not clear Codex state: %+v", updated.data)
			}
			updated.busy = false
			_, reconnect := updated.connectCodex()
			reconnected := reconnect().(actionResult)
			current, err = store.Config()
			if err != nil || reconnected.err != nil || !current.Codex || current.AutoRedeemCodex {
				t.Fatalf("reconnect config=%+v result=%+v err=%v", current, reconnected, err)
			}
		})
	}
}

func TestSignOutWaitsForAnInFlightCodexAction(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	store := local.Store(t.TempDir())
	unlock, err := store.LockCodexAction(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	called := make(chan struct{})
	m := model{ctx: ctx, store: store, signOut: func(context.Context) error {
		close(called)
		return nil
	}}
	_, signOut := m.disconnectCodex()
	done := make(chan actionResult, 1)
	go func() { done <- signOut().(actionResult) }()
	probe := time.NewTicker(10 * time.Millisecond)
	defer probe.Stop()
	for {
		cfg, err := store.Config()
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Codex {
			break
		}
		select {
		case <-probe.C:
		case <-ctx.Done():
			t.Fatal("Codex tracking did not stop")
		}
	}
	select {
	case <-called:
		t.Fatal("sign-out overlapped an in-flight Codex action")
	default:
	}
	unlock()
	if result := <-done; result.err != nil {
		t.Fatal(result.err)
	}
	select {
	case <-called:
	default:
		t.Fatal("sign-out did not run after releasing the lock")
	}
}

func TestQuittingWaitsForLoginCleanup(t *testing.T) {
	m := model{
		ctx: t.Context(), ready: true,
		data:   loaded{config: local.Config{Codex: true}, codexErr: codex.ErrSignedOut},
		signIn: func(ctx context.Context, _ func(context.Context, string) error) error { return ctx.Err() },
	}
	view, login := m.Update(tea.KeyPressMsg{Code: 'c'})
	view, cmd := view.Update(tea.KeyPressMsg{Code: 'q'})
	if cmd != nil {
		t.Fatal("quit before login cleanup")
	}
	_, cmd = view.Update(login())
	if cmd == nil {
		t.Fatal("quit did not finish after the login canceled")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected quit")
	}
}

func TestOfflineUsesLastReadAndSignedOutClearsIt(t *testing.T) {
	now := time.Date(2090, 4, 17, 7, 0, 0, 0, time.UTC)
	count := 1
	config := local.Config{Codex: true}
	m := model{ready: true, data: loaded{
		config: config, at: now, checkedAt: now,
		snapshot: reset.Snapshot{Available: &count, Grants: []reset.Grant{{ID: "test", Title: "Known grant", Expires: now.Add(time.Hour)}}},
	}}
	view, _ := m.Update(loaded{config: config, at: now.Add(time.Minute), codexErr: errors.New("offline")})
	if text := view.View().Content; !strings.Contains(text, "Known grant") ||
		!strings.Contains(text, "Last checked "+report.Time(now)) {
		t.Fatal(text)
	}
	finished, _ := view.Update(loaded{
		config: config, at: now.Add(time.Minute), codexErr: errors.New("offline"),
		finished: map[string]bool{"test": true},
	})
	if text := finished.View().Content; strings.Contains(text, "Known grant") {
		t.Fatal(text)
	}
	view, _ = view.Update(loaded{config: config, at: now.Add(time.Minute), codexErr: codex.ErrSignedOut})
	if text := view.View().Content; strings.Contains(text, "Known grant") ||
		!strings.Contains(text, "c sign in with ChatGPT") {
		t.Fatal(text)
	}
}

func TestCaughtBadgeRequiresRecentVerifiedRedemption(t *testing.T) {
	now := time.Date(2090, 4, 17, 7, 0, 0, 0, time.UTC)
	action := local.Action{At: now, Provider: "Codex", GrantExpiry: now.Add(12 * time.Minute)}
	d := loaded{at: now.Add(30 * time.Second), history: []local.Action{action}}
	if d.recentRedemption() != "" {
		t.Fatal("an unverified action was counted as redeemed")
	}
	d.history[0].Kind = local.CodexRedemptionVerified
	if text := d.recentRedemption(); !strings.Contains(text, "12m to spare") {
		t.Fatal(text)
	}
	d.at = now.Add(2 * time.Minute)
	if d.recentRedemption() != "" {
		t.Fatal("stale confirmation remained in the overview")
	}
}

func TestOverviewKeepsProviderStatusAboveLongGrantList(t *testing.T) {
	now := time.Date(2090, 4, 17, 7, 0, 0, 0, time.UTC)
	count := 12
	grants := make([]reset.Grant, count)
	for i := range grants {
		grants[i] = reset.Grant{Title: "Fixture grant", Expires: now.Add(time.Duration(i+1) * time.Hour)}
	}
	m := model{ready: true, width: 80, height: 24, data: loaded{
		at: now, config: local.Config{Codex: true},
		snapshot: reset.Snapshot{Available: &count, Grants: grants},
	}}
	view := m.View().Content
	if !strings.Contains(view, "Signed in · 12 banked") || !strings.Contains(view, "[CL] Claude  Disabled") {
		t.Fatal(view)
	}
}

func TestReconnectKeepsPreviousAccountOutOfOfflineView(t *testing.T) {
	now := time.Date(2090, 4, 17, 7, 0, 0, 0, time.UTC)
	count := 1
	config := local.Config{Codex: true}
	old := reset.Grant{Title: "Old account grant", Expires: now.Add(time.Hour)}
	m := model{ready: true, data: loaded{
		config: config, at: now, checkedAt: now,
		snapshot: reset.Snapshot{Available: &count, Grants: []reset.Grant{old}},
	}}
	view, _ := m.Update(actionResult{codexAuthChanged: true})
	view, _ = view.Update(loaded{
		config: config, at: now.Add(time.Minute), checkedAt: now, codexErr: errors.New("offline"),
		cached: []reset.Grant{old},
	})
	if text := view.View().Content; strings.Contains(text, old.Title) {
		t.Fatal(text)
	}
	fresh := reset.Grant{Title: "New account grant", Expires: now.Add(time.Hour)}
	view, _ = view.Update(loaded{
		config: config, at: now.Add(2 * time.Minute), checkedAt: now.Add(2 * time.Minute),
		snapshot: reset.Snapshot{Available: &count, Grants: []reset.Grant{fresh}},
	})
	view, _ = view.Update(loaded{config: config, at: now.Add(3 * time.Minute), codexErr: errors.New("offline")})
	if text := view.View().Content; !strings.Contains(text, fresh.Title) || strings.Contains(text, old.Title) {
		t.Fatal(text)
	}
}

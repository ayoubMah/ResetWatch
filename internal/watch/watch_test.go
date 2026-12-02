package watch

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"resetwatch/internal/local"
	"resetwatch/internal/notice"
	"resetwatch/internal/report"
	"resetwatch/internal/reset"
)

type redemption struct{ id, key string }

type reply struct {
	outcome  reset.Outcome
	err      error
	snapshot *reset.Snapshot
}

type fixture struct {
	snapshot reset.Snapshot
	replies  []reply
	calls    []redemption
	readErr  error
	reads    int
	onClose  func()
}

func (f *fixture) Read(context.Context) (reset.Snapshot, error) {
	f.reads++
	return f.snapshot, f.readErr
}

func (f *fixture) Redeem(_ context.Context, id, key string) (reset.Outcome, error) {
	f.calls = append(f.calls, redemption{id, key})
	if len(f.replies) == 0 {
		return "", errors.New("unexpected redemption attempt")
	}
	reply := f.replies[0]
	f.replies = f.replies[1:]
	if reply.snapshot != nil {
		f.snapshot = *reply.snapshot
	}
	return reply.outcome, reply.err
}

func (f *fixture) Close() {
	if f.onClose != nil {
		f.onClose()
	}
}

func snapshot(grants ...reset.Grant) reset.Snapshot {
	n := len(grants)
	return reset.Snapshot{Available: &n, Grants: grants, AccountID: "fixture-account"}
}

func setup(t *testing.T, options Options) (*watcher, *fixture, *time.Time, reset.Grant, *bytes.Buffer) {
	t.Helper()
	now := time.Date(2090, 9, 1, 7, 0, 0, 0, time.UTC)
	grant := reset.Grant{ID: "fixture-grant", Kind: reset.CodexRateLimits, Expires: now.Add(45 * time.Second)}
	f := &fixture{snapshot: snapshot(grant)}
	store := local.Store(t.TempDir())
	state, err := store.State()
	if err != nil {
		t.Fatal(err)
	}
	out := new(bytes.Buffer)
	w := &watcher{store: store, state: state, options: options, out: out,
		open: func(context.Context) (reset.Session, error) { return f, nil },
		now:  func() time.Time { return now },
	}
	return w, f, &now, grant, out
}

func step(t *testing.T, w *watcher, cfg local.Config) {
	t.Helper()
	if err := w.tick(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
}

func TestCodexPollHoldsSignOutLockThroughSessionClose(t *testing.T) {
	w, f, _, _, _ := setup(t, Options{})
	const lockName = "codex-action"
	checkLock := func() {
		t.Helper()
		inUse, err := w.store.InUse(lockName)
		if err != nil || !inUse {
			t.Fatalf("Codex session did not hold the sign-out lock, in use=%t err=%v", inUse, err)
		}
	}
	w.open = func(context.Context) (reset.Session, error) {
		checkLock()
		return f, nil
	}
	f.onClose = checkLock
	step(t, w, local.Config{Codex: true})
	if inUse, err := w.store.InUse(lockName); err != nil || inUse {
		t.Fatalf("Codex session did not release the sign-out lock, in use=%t err=%v", inUse, err)
	}
	if err := w.store.Configure(func(cfg *local.Config) { cfg.Codex = false }); err != nil {
		t.Fatal(err)
	}
	step(t, w, local.Config{Codex: true})
	if f.reads != 1 {
		t.Fatal("a stale poll opened Codex after tracking was disabled")
	}
}

func TestRedemptionWindowAndRetry(t *testing.T) {
	w, f, now, grant, out := setup(t, Options{AutoCodex: true})
	f.replies = []reply{{outcome: reset.NothingToReset}, {outcome: reset.NothingToReset}}
	cfg := local.Config{Codex: true}

	*now = grant.Expires.Add(-autoLead - time.Second)
	step(t, w, cfg)
	if len(f.calls) != 0 || w.nextDelay(cfg) != time.Second {
		t.Fatalf("before window: calls=%v delay=%s", f.calls, w.nextDelay(cfg))
	}
	*now = now.Add(time.Second)
	step(t, w, cfg)
	step(t, w, cfg)
	if len(f.calls) != 1 || w.nextDelay(cfg) != 15*time.Second {
		t.Fatalf("window start: calls=%v delay=%s", f.calls, w.nextDelay(cfg))
	}
	*now = now.Add(15 * time.Second)
	step(t, w, cfg)
	if len(f.calls) != 2 || f.calls[0] != f.calls[1] {
		t.Fatalf("retry changed logical request: %v", f.calls)
	}
	*now = grant.Expires
	step(t, w, cfg)
	if len(f.calls) != 2 || !strings.Contains(out.String(), "last reported no eligible usage window") {
		t.Fatalf("at expiry: calls=%v output=%s", f.calls, out)
	}
}

func TestSameDeadlineGrantsEachGetAFreshAttempt(t *testing.T) {
	w, f, now, grant, _ := setup(t, Options{AutoCodex: true})
	other := grant
	other.ID = "other-fixture"
	f.snapshot = snapshot(grant, other)
	f.replies = []reply{{outcome: reset.NothingToReset}, {outcome: reset.NothingToReset}}
	cfg := local.Config{Codex: true}

	step(t, w, cfg)
	if delay := w.nextDelay(cfg); delay != time.Second {
		t.Fatalf("second grant waits %s", delay)
	}
	*now = now.Add(time.Second)
	step(t, w, cfg)
	if f.reads != 2 || len(f.calls) != 2 || f.calls[0].id == f.calls[1].id || f.calls[0].key == f.calls[1].key {
		t.Fatalf("reads=%d redemptions=%v", f.reads, f.calls)
	}
}

func TestDryRunAndDefaultNeverConsume(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts Options
		text string
	}{
		{"default", Options{}, "Automatic redemption is off"},
		{"dry with no saved opt-in", Options{DryRun: true}, "Automatic redemption is off"},
		{"dry overrides opt-in", Options{DryRun: true, AutoCodex: true}, "Would ask Codex"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, f, _, _, out := setup(t, tt.opts)
			for i := 0; i < 2; i++ {
				step(t, w, local.Config{Codex: true})
			}
			if len(f.calls) != 0 || strings.Count(out.String(), tt.text) != 1 {
				t.Fatalf("calls=%v output=%s", f.calls, out)
			}
			state, err := w.store.State()
			if err != nil || tt.opts.DryRun && len(state.History) != 0 {
				t.Fatalf("dry run wrote history: %+v, %v", state, err)
			}
		})
	}
}

func TestSavedAutoRedemptionPreference(t *testing.T) {
	for _, tt := range []struct {
		name      string
		options   Options
		saved     bool
		tickSaved bool
		wantCalls int
	}{
		{"confirmed", Options{UseSavedAutoCodex: true}, true, true, 1},
		{"legacy profile", Options{UseSavedAutoCodex: true}, false, false, 0},
		{"disabled during check", Options{UseSavedAutoCodex: true}, false, true, 0},
		{"explicit false override", Options{}, true, true, 0},
		{"dry run", Options{UseSavedAutoCodex: true, DryRun: true}, true, true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, f, _, _, _ := setup(t, tt.options)
			if err := w.store.Configure(func(cfg *local.Config) { cfg.AutoRedeemCodex = tt.saved }); err != nil {
				t.Fatal(err)
			}
			f.replies = []reply{{outcome: reset.NothingToReset}}
			step(t, w, local.Config{Codex: true, AutoRedeemCodex: tt.tickSaved})
			if len(f.calls) != tt.wantCalls {
				t.Fatalf("calls=%v want %d", f.calls, tt.wantCalls)
			}
		})
	}
}

func TestPollRetriesAfterTemporaryStateWriteFailure(t *testing.T) {
	w, f, _, _, out := setup(t, Options{AutoCodex: true})
	path := filepath.Join(string(w.store), "state.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if delay := w.poll(ctx); delay != retryPoll || len(f.calls) != 0 || !strings.Contains(out.String(), "ResetWatch will retry") {
		t.Fatalf("delay=%s calls=%v output=%s", delay, f.calls, out)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f.replies = []reply{{outcome: reset.NothingToReset}}
	if delay := w.poll(ctx); delay != 15*time.Second || len(f.calls) != 1 || w.pollErr != "" {
		t.Fatalf("delay=%s calls=%v error=%q", delay, f.calls, w.pollErr)
	}
	persisted, err := w.store.State()
	if err != nil || len(persisted.History) < 2 || !strings.Contains(persisted.History[0].Text, "Watcher will retry") {
		t.Fatalf("recovery history = %+v, %v", persisted.History, err)
	}
}

func TestAutoRemindsBeforeFinalMinute(t *testing.T) {
	var sent []notice.Message
	w, f, now, grant, _ := setup(t, Options{AutoCodex: true, Notify: func(_ context.Context, message notice.Message) error {
		sent = append(sent, message)
		return nil
	}})
	*now = grant.Expires.Add(-leadTime)
	step(t, w, local.Config{Codex: true})
	if len(sent) != 1 || len(f.calls) != 0 || sent[0].Expires != grant.Expires {
		t.Fatalf("notifications=%v redemptions=%v", sent, f.calls)
	}
}

func TestLateDiscoveryAttemptsBeforeDesktopReminder(t *testing.T) {
	w, f, _, _, _ := setup(t, Options{AutoCodex: true})
	f.replies = []reply{{outcome: reset.NothingToReset}}
	sent := 0
	w.options.Notify = func(context.Context, notice.Message) error {
		if len(f.calls) != 1 {
			t.Fatal("notification delayed the redemption attempt")
		}
		sent++
		return nil
	}
	step(t, w, local.Config{Codex: true})
	if len(f.calls) != 1 || sent != 1 {
		t.Fatalf("redemptions=%v notifications=%d", f.calls, sent)
	}
}

func TestFailedNotificationSaveCanRetry(t *testing.T) {
	sent := 0
	w, _, _, grant, _ := setup(t, Options{Notify: func(context.Context, notice.Message) error {
		sent++
		return nil
	}})
	entry := local.Entry{Grant: grant, Reminded: true}
	w.state.ClaudeExpiry, w.state.ClaudeStage = grant.Expires, "reminded"
	cfg := local.Config{Claude: true, ClaudeExpiry: grant.Expires}
	path := filepath.Join(string(w.store), "state.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if w.remind(ctx, entry, false, false) == nil || w.claude(ctx, cfg) == nil {
		t.Fatal("expected a failed notification reservation")
	}
	if sent != 0 || w.state.Codex[grant.ID].Notified || w.state.ClaudeNotified {
		t.Fatalf("failed save reserved a notification, sent=%d", sent)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := w.remind(ctx, w.state.Codex[grant.ID], false, false); err != nil {
		t.Fatal(err)
	}
	if err := w.claude(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if sent != 2 {
		t.Fatalf("sent %d notifications, want 2", sent)
	}
}

func TestUnsentAttemptPreservesRetryState(t *testing.T) {
	w, f, now, grant, _ := setup(t, Options{AutoCodex: true})
	ctx := context.Background()
	entry := local.Entry{Grant: grant}
	path := filepath.Join(string(w.store), "state.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := w.attempt(ctx, f, entry, "fixture-account"); err == nil || w.state.Codex[grant.ID] != entry {
		t.Fatalf("failed key save changed the retry state: %v, %v", err, w.state.Codex[grant.ID])
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	w.now = func() time.Time {
		at := *now
		*now = grant.Expires
		return at
	}
	if err := w.attempt(ctx, f, entry, "fixture-account"); err != nil {
		t.Fatal(err)
	}
	persisted, err := w.store.State()
	if err != nil || len(f.calls) != 0 || w.state.Codex[grant.ID] != entry ||
		persisted.Codex[grant.ID].Key != "" || persisted.Codex[grant.ID].Tries != 0 {
		t.Fatalf("expired before send: calls=%v entry=%+v err=%v", f.calls, persisted.Codex[grant.ID], err)
	}
}

func TestLostResponseReusesPersistedRequestAfterRestart(t *testing.T) {
	w, f, now, grant, out := setup(t, Options{AutoCodex: true})
	empty := snapshot()
	f.replies = []reply{
		{err: errors.New("connection lost"), snapshot: &empty},
		{outcome: reset.AlreadyRedeemed},
	}
	cfg := local.Config{Codex: true}
	step(t, w, cfg)
	w.state, _ = w.store.State()
	if len(f.calls) != 1 || f.calls[0].key == "" || w.state.Codex[grant.ID].Key != f.calls[0].key {
		t.Fatalf("key was not durable: calls=%v state=%+v", f.calls, w.state)
	}
	*now = now.Add(15 * time.Second)
	step(t, w, cfg)
	f.snapshot = snapshot(grant) // A stale upstream read must not cause another attempt.
	w.state, _ = w.store.State()
	step(t, w, cfg)
	if len(f.calls) != 2 || f.calls[0] != f.calls[1] || f.calls[0].id != grant.ID {
		t.Fatalf("calls=%v", f.calls)
	}
	if w.state.Codex[grant.ID].Status != local.Verified || !strings.Contains(out.String(), "verified in refreshed limits") {
		t.Fatalf("state=%+v output=%s", w.state.Codex[grant.ID], out)
	}
}

func TestVerificationWaitsForCompleteSnapshotOfSameAccount(t *testing.T) {
	w, f, _, grant, _ := setup(t, Options{AutoCodex: true})
	incomplete := snapshot()
	*incomplete.Available = 1
	f.replies = []reply{{outcome: reset.Reset, snapshot: &incomplete}}
	cfg := local.Config{Codex: true}
	step(t, w, cfg)
	if f.reads != 2 || w.state.Codex[grant.ID].Status != local.Pending {
		t.Fatalf("reads=%d status=%s", f.reads, w.state.Codex[grant.ID].Status)
	}
	f.snapshot = snapshot()
	f.snapshot.AccountID = "another-fixture-account"
	step(t, w, cfg)
	if w.state.Codex[grant.ID].Status != local.Pending {
		t.Fatal("verified against a different account")
	}
	f.snapshot = snapshot()
	step(t, w, cfg)
	if len(f.calls) != 1 || w.state.Codex[grant.ID].Status != local.Verified {
		t.Fatalf("calls=%v status=%s", f.calls, w.state.Codex[grant.ID].Status)
	}
}

func TestUnsupportedAndNonExpiringCreditsStayUnspent(t *testing.T) {
	w, f, _, grant, out := setup(t, Options{AutoCodex: true})
	grant.Kind = "unknown"
	extra := reset.Grant{ID: "no-expiry", Kind: reset.CodexRateLimits}
	f.snapshot = snapshot(grant, extra)
	step(t, w, local.Config{Codex: true})
	if len(f.calls) != 0 || !strings.Contains(out.String(), "unsupported for automatic redemption") {
		t.Fatalf("calls=%v output=%s", f.calls, out)
	}
}

func TestClaudeReminderAndOfflineExpiry(t *testing.T) {
	w, f, now, grant, out := setup(t, Options{})
	cfg := local.Config{Codex: true, Claude: true, ClaudeExpiry: grant.Expires}
	step(t, w, cfg)
	f.readErr = errors.New("offline")
	*now = grant.Expires.Add(time.Second)
	step(t, w, cfg)
	step(t, w, cfg)
	if len(f.calls) != 0 || strings.Count(out.String(), report.ClaudeUsage) != 2 ||
		strings.Count(out.String(), "deadline passed without a confirmed") != 1 ||
		strings.Count(out.String(), "offline") != 1 {
		t.Fatalf("calls=%v output=%s", f.calls, out)
	}
}

func TestDesktopNotifiesOncePerDeadlineAfterConsoleReminder(t *testing.T) {
	w, f, _, grant, out := setup(t, Options{})
	cfg := local.Config{Codex: true, Claude: true, ClaudeExpiry: grant.Expires}
	step(t, w, cfg)

	var messages []string
	w.options.Notify = func(_ context.Context, message notice.Message) error {
		messages = append(messages, message.Title+" | "+message.Body+" | "+message.ActionURL)
		return nil
	}
	f.readErr = errors.New("offline")
	step(t, w, cfg)
	persisted, err := w.store.State()
	if err != nil {
		t.Fatal(err)
	}
	w.state = persisted
	step(t, w, cfg)
	f.readErr = nil
	step(t, w, cfg)
	if len(f.calls) != 0 || len(messages) != 2 ||
		!strings.Contains(messages[0], report.ClaudeUsage) ||
		!strings.Contains(messages[1], "Last seen grant") ||
		strings.Count(out.String(), "Desktop notification sent") != 2 {
		t.Fatalf("calls=%v messages=%v output=%s", f.calls, messages, out)
	}
}

func TestDryRunDisablesDesktopNotifications(t *testing.T) {
	w, _, _, grant, _ := setup(t, Options{DryRun: true, AutoCodex: true})
	w.options.Notify = func(context.Context, notice.Message) error {
		t.Fatal("dry run attempted a desktop notification")
		return nil
	}
	step(t, w, local.Config{Codex: true, Claude: true, ClaudeExpiry: grant.Expires})
}

func TestOfflineReminderSkipsGrantMissingFromLastSuccessfulCheck(t *testing.T) {
	w, f, now, _, _ := setup(t, Options{})
	cfg := local.Config{Codex: true}
	step(t, w, cfg)
	*now = now.Add(time.Second)
	f.snapshot = snapshot()
	step(t, w, cfg)
	f.readErr = errors.New("offline")
	w.options.Notify = func(context.Context, notice.Message) error {
		t.Fatal("sent a cached alert for a grant missing from the last successful check")
		return nil
	}
	step(t, w, cfg)
}

package main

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
	"resetwatch/internal/report"
	"resetwatch/internal/reset"
)

type readOnlyFixture struct {
	t     *testing.T
	value reset.Snapshot
}

func (s readOnlyFixture) Read(context.Context) (reset.Snapshot, error) { return s.value, nil }
func (s readOnlyFixture) Close()                                       {}
func (s readOnlyFixture) Redeem(context.Context, string, string) (reset.Outcome, error) {
	s.t.Fatal("read-only command attempted redemption")
	return "", errors.New("unexpected redemption")
}

func TestCheckDisplaysLocalTimeWithoutWritingFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resetwatch")
	t.Setenv("RESETWATCH_HOME", dir)
	expiry := time.Date(2090, 9, 1, 7, 0, 0, 0, time.UTC)
	count := 2
	open := func(context.Context) (reset.Session, error) {
		return readOnlyFixture{t, reset.Snapshot{Available: &count, Grants: []reset.Grant{
			{ID: "test-1", Kind: reset.CodexRateLimits, Expires: expiry, Description: "Weekly and five-hour windows"},
		}}}, nil
	}
	var out bytes.Buffer
	if err := execute(context.Background(), []string{"check"}, &out, open); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"2 banked reset", report.Time(expiry), "Weekly and five-hour", "did not return details"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("missing %q in %s", s, &out)
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("read-only check touched the directory: %v", err)
	}
}

func TestConfigureAndCheckClaudeOnly(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RESETWATCH_HOME", dir)
	ctx := context.Background()
	open := func(context.Context) (reset.Session, error) {
		t.Fatal("Codex was disabled")
		return nil, errors.New("unexpected Codex access")
	}
	var out bytes.Buffer
	for _, args := range [][]string{
		{"configure", "--codex=false"},
		{"claude", "--expires", "2090-10-12T19:30:00+02:00"},
		{"check"},
	} {
		if err := execute(ctx, args, &out, open); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if !strings.Contains(out.String(), report.ClaudeUsage) || !strings.Contains(out.String(), "Codex enabled: false") {
		t.Fatalf("output: %s", &out)
	}
	if err := execute(ctx, []string{"claude", "--clear"}, &out, open); err != nil {
		t.Fatal(err)
	}
	cfg, err := local.Store(dir).Config()
	if err != nil || cfg.Codex || !cfg.Claude || !cfg.ClaudeExpiry.IsZero() {
		t.Fatalf("config=%+v err=%v", cfg, err)
	}
}

func TestCommandsRejectInvalidArguments(t *testing.T) {
	t.Setenv("RESETWATCH_HOME", t.TempDir())
	for _, args := range [][]string{
		{"other"}, {"run", "extra"}, {"check", "--auto-redeem-codex"},
		{"watch"}, {"watch", "register"}, {"notify"}, {"notify", "test", "--real"},
		{"run", "--notify", "--background", "--auto-redeem-codex"},
		{"claude", "--expires", "2090-10-12"}, {"claude"}, {"configure", "--claude=maybe"},
	} {
		if err := execute(context.Background(), args, &bytes.Buffer{}, nil); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	for _, args := range [][]string{{"--help"}, {"--version"}, {"run", "--help"}, {"configure"}} {
		if err := execute(context.Background(), args, &bytes.Buffer{}, nil); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestRunWithBothFlagsUsesDryRun(t *testing.T) {
	store := local.Store(t.TempDir())
	t.Setenv("RESETWATCH_HOME", string(store))
	unlock, err := store.Lock("watcher")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 1
	open := func(context.Context) (reset.Session, error) {
		cancel() // Finish the loop after its first poll.
		return readOnlyFixture{t, reset.Snapshot{Available: &n, Grants: []reset.Grant{
			{ID: "test", Kind: reset.CodexRateLimits, Expires: time.Now().Add(time.Minute)},
		}}}, nil
	}
	var out bytes.Buffer
	if err := execute(ctx, []string{"run", "--dry-run", "--auto-redeem-codex"}, &out, open); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Would ask Codex") {
		t.Fatalf("output: %s", &out)
	}
}

func TestDryRunReflectsSavedPreferenceAndExplicitOverride(t *testing.T) {
	t.Setenv("RESETWATCH_HOME", t.TempDir())
	ctx := context.Background()
	if err := execute(ctx, []string{"configure", "--auto-redeem-codex=true"}, &bytes.Buffer{}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		args []string
		text string
	}{
		{[]string{"run", "--dry-run"}, "Would ask Codex"},
		{[]string{"run", "--dry-run", "--auto-redeem-codex=false"}, "Automatic redemption is off"},
	} {
		poll, cancel := context.WithCancel(ctx)
		n := 1
		open := func(context.Context) (reset.Session, error) {
			cancel()
			return readOnlyFixture{t, reset.Snapshot{Available: &n, Grants: []reset.Grant{
				{ID: "test", Kind: reset.CodexRateLimits, Expires: time.Now().Add(45 * time.Second)},
			}}}, nil
		}
		var out bytes.Buffer
		err := execute(poll, tt.args, &out, open)
		cancel()
		if err != nil || !strings.Contains(out.String(), tt.text) {
			t.Fatalf("args=%v output=%s error=%v", tt.args, &out, err)
		}
	}
}

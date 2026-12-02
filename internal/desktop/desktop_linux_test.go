package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"resetwatch/internal/notice"
)

func TestLinuxNotifyPassesLiteralTextToNotifySend(t *testing.T) {
	record := filepath.Join(t.TempDir(), "arguments")
	t.Setenv("RESETWATCH_FIXTURE_NOTIFY_ARGS", record)
	fakeNotifySend(t, `printf '%s\n' "$@" > "$RESETWATCH_FIXTURE_NOTIFY_ARGS"`)
	message := notice.Message{Title: "--title", Body: "Weekly & <5h>", Detail: "Expires at 10:00"}
	if err := Notify(t.Context(), message); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(record)
	const want = "--app-name=ResetWatch\n--\n--title\nWeekly &amp; &lt;5h&gt;\nExpires at 10:00\n"
	if err != nil || string(args) != want {
		t.Fatalf("notify-send arguments = %q, err=%v, want %q", args, err, want)
	}
}

func TestLinuxNotifyExplainsMissingToolOrSession(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if err := TestNotification(t.Context()); err == nil || !strings.Contains(err.Error(), "notify-send is missing") {
		t.Fatalf("missing tool error = %v", err)
	}
	fakeNotifySend(t, "printf 'No session notification service\n' >&2\nexit 1")
	if err := TestNotification(t.Context()); err == nil || !strings.Contains(err.Error(), "graphical desktop session") ||
		!strings.Contains(err.Error(), "No session notification service") {
		t.Fatalf("missing session error = %v", err)
	}
}

func TestLinuxNotifyHonorsDeadline(t *testing.T) {
	fakeNotifySend(t, "exec /bin/sleep 30")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := TestNotification(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("notification error = %v", err)
	}
}

func fakeNotifySend(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "notify-send"), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
}

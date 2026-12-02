//go:build linux || darwin

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"resetwatch/internal/local"
	"resetwatch/internal/reset"
)

func TestUnixBackgroundUsesExplicitProfileAndLogsToStdout(t *testing.T) {
	defaultStore := local.Store(t.TempDir())
	t.Setenv("RESETWATCH_HOME", string(defaultStore))
	if err := defaultStore.Configure(func(cfg *local.Config) { cfg.Codex = false }); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	count := 0
	calls := 0
	open := func(context.Context) (reset.Session, error) {
		calls++
		cancel()
		return readOnlyFixture{t, reset.Snapshot{Available: &count}}, nil
	}
	var out bytes.Buffer
	if err := execute(ctx, []string{"run", "--background", "--home", home}, &out, open); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !strings.Contains(out.String(), "ResetWatch watcher started") {
		t.Fatalf("provider calls=%d, output=%s", calls, &out)
	}
}

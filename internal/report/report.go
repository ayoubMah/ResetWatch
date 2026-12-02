// Package report formats CLI and dashboard output.
package report

import (
	"context"
	"fmt"
	"slices"
	"time"

	"resetwatch/internal/desktop"
	"resetwatch/internal/local"
	"resetwatch/internal/reset"
)

const ClaudeUsage = "https://claude.ai/settings/usage"

func Time(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04:05 MST (Z07:00)")
}

func Title(grant reset.Grant) string {
	if grant.Title != "" {
		return grant.Title
	}
	if grant.Kind == reset.CodexRateLimits {
		return "Codex usage reset"
	}
	return "Earned reset"
}

func Grant(grant reset.Grant) string {
	expiry := "no expiry reported"
	if !grant.Expires.IsZero() {
		expiry = "expires " + Time(grant.Expires)
	}
	return fmt.Sprintf("%s | %s | %s", Title(grant), expiry, Coverage(grant))
}

func Coverage(grant reset.Grant) string {
	if grant.Description != "" {
		return grant.Description
	}
	if grant.Kind == reset.CodexRateLimits {
		return "Refills eligible Codex usage windows"
	}
	return "Coverage unavailable"
}

func Sort(grants []reset.Grant) {
	slices.SortFunc(grants, func(a, b reset.Grant) int {
		if a.Expires.IsZero() && !b.Expires.IsZero() {
			return 1
		}
		if !a.Expires.IsZero() && b.Expires.IsZero() {
			return -1
		}
		return a.Expires.Compare(b.Expires)
	})
}

func Read(ctx context.Context, open reset.Open) (reset.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	session, err := open(ctx)
	if err != nil {
		return reset.Snapshot{}, err
	}
	defer session.Close()
	snapshot, err := session.Read(ctx)
	if err != nil {
		return reset.Snapshot{}, fmt.Errorf("Signed in with ChatGPT. Grant check failed. %w", err)
	}
	Sort(snapshot.Grants)
	return snapshot, nil
}

func Codex(snapshot reset.Snapshot) []string {
	lines := CodexStatus(snapshot, time.Now())
	for _, grant := range snapshot.Grants {
		lines = append(lines, "  "+Grant(grant))
	}
	return lines
}

func CodexStatus(snapshot reset.Snapshot, now time.Time) []string {
	lines := []string{"Codex: signed in with ChatGPT"}
	if snapshot.Available == nil {
		return append(lines, "  Earned-reset information unavailable. Check your Codex CLI version.")
	}
	lines = append(lines, fmt.Sprintf("  %d banked reset(s) available", *snapshot.Available))
	var next time.Time
	for _, grant := range snapshot.Grants {
		if grant.Expires.After(now) && (next.IsZero() || grant.Expires.Before(next)) {
			next = grant.Expires
		}
	}
	if !next.IsZero() {
		lines = append(lines, "  Next expiry: "+Time(next))
	}
	if *snapshot.Available > len(snapshot.Grants) {
		lines = append(lines, "  Codex did not return details for every available reset.")
	}
	return lines
}

func Reminders(store local.Store) string {
	if !desktop.Supported() {
		if desktop.WatcherSupported() {
			return "Watcher: run resetwatch watch status."
		}
		return "Reminders: run resetwatch run to watch deadlines in a terminal."
	}
	active, err := store.InUse(local.ReminderLock)
	switch {
	case err != nil:
		return "Desktop reminders: status unavailable. Run resetwatch watch status."
	case active:
		return "Desktop reminders: running."
	default:
		return "Desktop reminders: idle. Run resetwatch watch install to enable them."
	}
}

func Claude(cfg local.Config, now time.Time) string {
	if cfg.ClaudeExpiry.IsZero() {
		return "Claude: set a deadline with resetwatch claude --expires <RFC3339>"
	}
	when := "expires " + Time(cfg.ClaudeExpiry)
	if !now.Before(cfg.ClaudeExpiry) {
		when = "deadline passed " + Time(cfg.ClaudeExpiry)
	}
	return "Claude manual reset: " + when + " | " + ClaudeUsage
}

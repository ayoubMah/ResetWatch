package report

import (
	"strings"
	"testing"
	"time"

	"resetwatch/internal/local"
	"resetwatch/internal/reset"
)

func TestCodexReportDistinguishesUnavailableAndZero(t *testing.T) {
	if lines := Codex(reset.Snapshot{}); len(lines) != 2 || !strings.Contains(lines[0], "signed in") ||
		!strings.Contains(lines[1], "information unavailable") {
		t.Fatalf("unavailable output: %v", lines)
	}
	zero := 0
	if lines := Codex(reset.Snapshot{Available: &zero}); len(lines) != 2 || !strings.Contains(lines[1], "0 banked") {
		t.Fatalf("zero-count output: %v", lines)
	}
}

func TestCodexNextExpiryIsTheEarliestFutureDeadline(t *testing.T) {
	now := time.Date(2090, 10, 12, 9, 0, 0, 0, time.UTC)
	count := 3
	snapshot := reset.Snapshot{Available: &count, Grants: []reset.Grant{
		{Expires: now.Add(time.Hour)}, {Expires: now.Add(-time.Hour)}, {Expires: now.Add(time.Minute)},
	}}
	lines := CodexStatus(snapshot, now)
	if len(lines) != 3 || !strings.Contains(lines[2], "Next expiry: "+Time(now.Add(time.Minute))) {
		t.Fatal(lines)
	}
}

func TestExpiringGrantsSortBeforeGrantsWithNoExpiry(t *testing.T) {
	expiry := time.Date(2090, 12, 12, 9, 0, 0, 0, time.UTC)
	grants := []reset.Grant{
		{ID: "unknown"},
		{ID: "later", Kind: reset.CodexRateLimits, Expires: expiry.Add(time.Hour)},
		{ID: "sooner", Title: "Weekly reset", Kind: reset.CodexRateLimits, Expires: expiry},
	}
	Sort(grants)
	if grants[0].ID != "sooner" || grants[1].ID != "later" || grants[2].ID != "unknown" {
		t.Fatalf("sorted grants: %+v", grants)
	}
	if text := Grant(grants[0]); !strings.Contains(text, Time(expiry)) || !strings.Contains(text, "eligible Codex") {
		t.Fatalf("known coverage output: %s", text)
	}
	if text := Grant(grants[2]); !strings.Contains(text, "no expiry reported") || !strings.Contains(text, "Coverage unavailable") {
		t.Fatalf("unknown coverage output: %s", text)
	}
}

func TestClaudeReportShowsManualDeadlineStatus(t *testing.T) {
	now := time.Date(2090, 12, 12, 9, 0, 0, 0, time.UTC)
	if text := Claude(local.Config{}, now); !strings.Contains(text, "--expires") {
		t.Fatalf("missing deadline output: %s", text)
	}
	cfg := local.Config{ClaudeExpiry: now}
	if text := Claude(cfg, now); !strings.Contains(text, "deadline passed") || !strings.Contains(text, ClaudeUsage) {
		t.Fatalf("expired deadline output: %s", text)
	}
}

package browser

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestOpenRejectsUnusableDestinationsBeforeLaunching(t *testing.T) {
	for _, target := range []string{"http://example.test", "https:///no-host", "https://user@example.test", "file:///example"} {
		if err := Open(t.Context(), target); err == nil || !strings.Contains(err.Error(), "HTTPS URL") {
			t.Errorf("%q returned %v", target, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Open(ctx, "https://example.test"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

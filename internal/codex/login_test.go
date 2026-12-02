package codex

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBrowserSignInWaitsForItsOwnCompletion(t *testing.T) {
	for _, mode := range []string{"login-ok", "login-reconnect"} {
		t.Run(mode, func(t *testing.T) {
			c, ctx := loginFixture(t, mode)
			var visits []string
			err := c.signIn(ctx, func(_ context.Context, address string) error {
				visits = append(visits, address)
				return nil
			})
			if err != nil || len(visits) != 1 || visits[0] != "https://auth.openai.com/fixture" {
				t.Fatalf("sign-in result %v, visits %v", err, visits)
			}
		})
	}
}

func TestBrowserSignInRejectsUntrustedDestination(t *testing.T) {
	c, ctx := loginFixture(t, "login-unsafe")
	err := c.signIn(ctx, func(context.Context, string) error {
		t.Fatal("opened an untrusted browser destination")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "official ChatGPT sign-in URL") {
		t.Fatalf("sign-in result %v", err)
	}
}

func TestBrowserSignInCanBeCanceled(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "canceled")
	t.Setenv("RESETWATCH_FIXTURE_CANCEL_MARKER", marker)
	c, ctx := loginFixture(t, "login-cancel")
	loginCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	err := c.signIn(loginCtx, func(context.Context, string) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("sign-in result %v", err)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "fixture-login" {
		t.Fatalf("fixture did not receive cancellation: %s %v", data, err)
	}
}

func TestSignOutUsesOfficialMethodAndVerifiesAccount(t *testing.T) {
	for _, tt := range []struct {
		mode string
		want string
	}{
		{mode: "logout-ok"},
		{mode: "signed-out"},
		{mode: "api-key"},
		{mode: "logout-error", want: "account/logout failed"},
		{mode: "logout-unconfirmed", want: "still reports a ChatGPT sign-in"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			c, ctx := loginFixture(t, tt.mode)
			err := c.signOut(ctx)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("signOut error = %v, want %q", err, tt.want)
			}
		})
	}
}

func loginFixture(t *testing.T, mode string) (*client, context.Context) {
	t.Helper()
	t.Setenv("RESETWATCH_STDIO_FIXTURE", mode)
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	c, err := startProcess(ctx, stop, exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdioFixture$"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c, ctx
}

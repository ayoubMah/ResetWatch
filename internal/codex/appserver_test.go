package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"resetwatch/internal/reset"
)

func TestReadsOnlyEarnedGrantDetailsOverStdio(t *testing.T) {
	session, ctx, err := fixture(t, "banked")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := session.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Available == nil || *snapshot.Available != 3 || len(snapshot.Grants) != 2 || snapshot.Complete() {
		t.Fatalf("snapshot: %+v", snapshot)
	}
	first := snapshot.Grants[0]
	if first.ID != "fixture-bank-1" || first.Kind != reset.CodexRateLimits ||
		first.Title != "Full reset (Weekly + 5 hr)" || !first.Expires.Equal(time.Unix(1800000000, 0)) ||
		first.Description != "Refills the weekly and five-hour windows." {
		t.Fatalf("grant: %+v", first)
	}
	if !snapshot.Grants[1].Expires.IsZero() || snapshot.AccountID != "fixture-account" {
		t.Fatalf("unexpected expiry or account: %+v", snapshot)
	}
}

func TestZeroAndUnavailableAreDistinct(t *testing.T) {
	for _, mode := range []string{"zero", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			session, ctx, err := fixture(t, mode)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := session.Read(ctx)
			if err != nil || len(snapshot.Grants) != 0 || (mode == "zero") != snapshot.Complete() {
				t.Fatalf("snapshot=%+v err=%v", snapshot, err)
			}
		})
	}
}

func TestSpecificRedemptionAndReadbackOverStdio(t *testing.T) {
	session, ctx, err := fixture(t, "consume")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Redeem(ctx, "", "test-key"); err == nil {
		t.Fatal("allowed unnamed grant")
	}
	snapshot, err := session.Read(ctx)
	if err != nil || !snapshot.Has("fixture-bank-1") {
		t.Fatalf("before: %+v %v", snapshot, err)
	}
	for _, want := range []reset.Outcome{reset.Reset, reset.AlreadyRedeemed} {
		got, err := session.Redeem(ctx, "fixture-bank-1", "fixture-key")
		if err != nil || got != want {
			t.Fatalf("outcome: %s %v, want %s", got, err, want)
		}
	}
	snapshot, err = session.Read(ctx)
	if err != nil || !snapshot.Complete() || *snapshot.Available != 0 {
		t.Fatalf("after: %+v %v", snapshot, err)
	}
}

func TestRequiresOfficialChatGPTSignIn(t *testing.T) {
	_, _, err := fixture(t, "signed-out")
	if err == nil || !strings.Contains(err.Error(), "codex login") {
		t.Fatalf("got %v", err)
	}
}

func fixture(t *testing.T, mode string) (reset.Session, context.Context, error) {
	t.Helper()
	t.Setenv("RESETWATCH_STDIO_FIXTURE", mode)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	session, err := openCommand(ctx, os.Args[0], "-test.run=^TestStdioFixture$")
	if err == nil {
		t.Cleanup(session.Close)
	}
	return session, ctx, err
}

// TestStdioFixture also runs as a child process. It never uses the real Codex CLI.
func TestStdioFixture(t *testing.T) {
	mode := os.Getenv("RESETWATCH_STDIO_FIXTURE")
	if mode == "" {
		return
	}
	if err := serveFixture(mode); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.Exit(0)
}

func serveFixture(mode string) error {
	banked, err := os.ReadFile("testdata/banked.json")
	if err != nil {
		return err
	}
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	initialized, consumed, loginComplete, loggedOut := false, false, false, false
	for scanner.Scan() {
		var request struct {
			ID     int
			Method string
			Params json.RawMessage
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			return err
		}
		var result any
		loginStarted := false
		switch request.Method {
		case "initialize":
			// A string-ID server request may appear before the response.
			if err := encoder.Encode(map[string]any{"method": "test/event", "id": "server-1"}); err != nil {
				return err
			}
			result = struct{}{}
		case "initialized":
			initialized = true
			continue
		case "account/read":
			if !initialized || request.ID == 0 || string(request.Params) != `{"refreshToken":false}` {
				return fmt.Errorf("invalid account/read")
			}
			result = json.RawMessage(`{"account":{"type":"chatgpt"},"requiresOpenaiAuth":true}`)
			if mode == "signed-out" || loggedOut || (strings.HasPrefix(mode, "login-") && mode != "login-reconnect" && !loginComplete) {
				result = json.RawMessage(`{"account":null,"requiresOpenaiAuth":true}`)
			}
			if mode == "api-key" {
				result = json.RawMessage(`{"account":{"type":"apiKey"},"requiresOpenaiAuth":true}`)
			}
		case "account/logout":
			if !strings.HasPrefix(mode, "logout-") || request.ID == 0 || len(request.Params) != 0 {
				return fmt.Errorf("unexpected logout request")
			}
			if mode == "logout-error" {
				if err := encoder.Encode(map[string]any{"id": request.ID, "error": map[string]int{"code": -32000}}); err != nil {
					return err
				}
				continue
			}
			result = struct{}{}
			loggedOut = mode == "logout-ok"
		case "account/login/start":
			if !strings.HasPrefix(mode, "login-") || string(request.Params) != `{"type":"chatgpt"}` {
				return fmt.Errorf("unexpected login request")
			}
			authURL := "https://auth.openai.com/fixture"
			if mode == "login-unsafe" {
				authURL = "https://openai.com.example.net/fixture"
			}
			result = map[string]string{"type": "chatgpt", "loginId": "fixture-login", "authUrl": authURL}
			loginStarted = true
		case "account/login/cancel":
			if mode != "login-unsafe" && mode != "login-cancel" || string(request.Params) != `{"loginId":"fixture-login"}` {
				return fmt.Errorf("unexpected login cancellation")
			}
			if marker := os.Getenv("RESETWATCH_FIXTURE_CANCEL_MARKER"); marker != "" {
				if err := os.WriteFile(marker, []byte("fixture-login"), 0600); err != nil {
					return err
				}
			}
			result = struct{}{}
		case readLimits:
			if string(request.Params) != `{"excludeResetCreditDetails":false}` {
				return fmt.Errorf("did not request grant details")
			}
			switch {
			case mode == "zero" || consumed:
				result = json.RawMessage(`{"rateLimits":{},"rateLimitResetCredits":{"availableCount":0,"credits":[]}}`)
			case mode == "unavailable":
				result = json.RawMessage(`{"rateLimits":{}}`)
			default:
				result = json.RawMessage(banked)
			}
		case consume:
			if mode != "consume" ||
				string(request.Params) != `{"creditId":"fixture-bank-1","idempotencyKey":"fixture-key"}` {
				return fmt.Errorf("unexpected redemption request")
			}
			outcome := reset.Reset
			if consumed {
				outcome = reset.AlreadyRedeemed
			}
			consumed = true
			result = map[string]reset.Outcome{"outcome": outcome}
		default:
			return fmt.Errorf("unexpected method %s", request.Method)
		}
		if err := encoder.Encode(map[string]any{"id": request.ID, "result": result}); err != nil {
			return err
		}
		if loginStarted && (mode == "login-ok" || mode == "login-reconnect") {
			for _, notification := range []string{
				`{"method":"account/login/completed","params":{"loginId":"another-login","success":false}}`,
				`{"method":"account/login/completed","params":{"loginId":"fixture-login","success":true}}`,
			} {
				if err := encoder.Encode(json.RawMessage(notification)); err != nil {
					return err
				}
			}
			loginComplete = true
		}
	}
	return scanner.Err()
}

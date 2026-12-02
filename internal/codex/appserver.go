// Package codex uses the locally installed Codex CLI's App Server over stdio.
package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"

	"resetwatch/internal/reset"
)

const (
	readLimits = "account/rateLimits/read"
	consume    = "account/rateLimitResetCredit/consume"
)

var (
	ErrSignedOut  = errors.New("Codex is signed out of ChatGPT. Run codex login and choose Sign in with ChatGPT")
	ErrCLIMissing = errors.New("Codex CLI is missing from PATH. Install it and run codex login")
)

type message struct {
	ID     int    `json:"id,omitempty"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type client struct {
	stdin io.WriteCloser
	send  *json.Encoder
	lines chan []byte
	stop  context.CancelFunc
	wait  func() error
	next  int
}

type frame struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct{ Code int }
}

func Open(ctx context.Context) (reset.Session, error) {
	binary, err := Find()
	if err != nil {
		return nil, ErrCLIMissing
	}
	return OpenPath(ctx, binary)
}

func Find() (string, error) { return exec.LookPath("codex") }

func OpenPath(ctx context.Context, binary string) (reset.Session, error) {
	processCtx, stop := context.WithCancel(ctx)
	return openProcess(ctx, stop, appServerCommand(processCtx, binary))
}

func openCommand(ctx context.Context, path string, args ...string) (reset.Session, error) {
	processCtx, stop := context.WithCancel(ctx)
	return openProcess(ctx, stop, exec.CommandContext(processCtx, path, args...))
}

func openProcess(ctx context.Context, stop context.CancelFunc, cmd *exec.Cmd) (reset.Session, error) {
	c, err := startProcess(ctx, stop, cmd)
	if err != nil {
		return nil, err
	}
	if err := c.checkSignIn(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func startProcess(ctx context.Context, stop context.CancelFunc, cmd *exec.Cmd) (*client, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return nil, fmt.Errorf("open Codex App Server input: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stop()
		stdin.Close()
		return nil, fmt.Errorf("open Codex App Server output: %w", err)
	}
	if err := cmd.Start(); err != nil {
		stop()
		stdin.Close()
		stdout.Close()
		return nil, fmt.Errorf("start Codex App Server: %w", err)
	}
	c := &client{
		stdin: stdin, send: json.NewEncoder(stdin), lines: make(chan []byte),
		stop: stop, wait: cmd.Wait,
	}
	scanCtx, stopScan := context.WithCancel(context.WithoutCancel(ctx))
	c.stop = func() {
		stopScan()
		stop()
	}
	go c.scan(scanCtx, stdout)

	params := map[string]any{
		"clientInfo":   map[string]string{"name": "resetwatch", "title": "ResetWatch", "version": "0.1.0"},
		"capabilities": map[string]bool{"experimentalApi": true},
	}
	if err := c.call(ctx, "initialize", params, nil); err != nil {
		c.Close()
		return nil, err
	}
	if err := c.send.Encode(message{Method: "initialized"}); err != nil {
		c.Close()
		return nil, errors.New("Codex App Server disconnected during initialization")
	}
	return c, nil
}

func (c *client) checkSignIn(ctx context.Context) error {
	var auth struct {
		Account *struct{ Type string }
	}
	if err := c.call(ctx, "account/read", map[string]bool{"refreshToken": false}, &auth); err != nil {
		return err
	}
	if auth.Account == nil || auth.Account.Type != "chatgpt" {
		return ErrSignedOut
	}
	return nil
}

func (c *client) scan(ctx context.Context, stdout io.Reader) {
	defer close(c.lines)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	for scanner.Scan() {
		select {
		case c.lines <- []byte(scanner.Text()):
		case <-ctx.Done():
			return
		}
	}
}

func (c *client) call(ctx context.Context, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.next++
	if err := c.send.Encode(message{ID: c.next, Method: method, Params: params}); err != nil {
		return fmt.Errorf("Codex %s could not send request", method)
	}
	for {
		reply, err := c.receive(ctx)
		if err != nil {
			return fmt.Errorf("Codex %s: %w", method, err)
		}
		if reply.Method != "" || string(reply.ID) != strconv.Itoa(c.next) {
			continue
		}
		if reply.Error != nil {
			if reply.Error.Code == -32601 {
				return fmt.Errorf("Codex %s is unavailable. Update your Codex CLI", method)
			}
			return fmt.Errorf("Codex %s failed (RPC code %d)", method, reply.Error.Code)
		}
		if len(reply.Result) == 0 || string(reply.Result) == "null" {
			return fmt.Errorf("Codex %s returned no result", method)
		}
		if result != nil && json.Unmarshal(reply.Result, result) != nil {
			return fmt.Errorf("Codex %s returned an invalid result", method)
		}
		return nil
	}
}

func (c *client) receive(ctx context.Context) (frame, error) {
	select {
	case <-ctx.Done():
		return frame{}, ctx.Err()
	case line, ok := <-c.lines:
		if !ok {
			return frame{}, errors.New("lost the App Server connection")
		}
		var reply frame
		if err := json.Unmarshal(line, &reply); err != nil {
			return frame{}, errors.New("invalid JSON from Codex App Server")
		}
		return reply, nil
	}
}

func (c *client) Close() {
	c.stdin.Close()
	c.stop()
	c.wait()
}

func (c *client) Read(ctx context.Context) (reset.Snapshot, error) {
	var response struct {
		RateLimits            json.RawMessage
		AccountID             string
		RateLimitResetCredits *struct {
			AvailableCount *int
			Credits        []struct {
				ID          string
				ResetType   string
				Status      string
				ExpiresAt   *int64
				Title       string
				Description string
			}
		}
	}
	if err := c.call(ctx, readLimits, map[string]bool{"excludeResetCreditDetails": false}, &response); err != nil {
		return reset.Snapshot{}, err
	}
	if len(response.RateLimits) == 0 || response.RateLimits[0] != '{' {
		return reset.Snapshot{}, errors.New("Codex returned no rate-limit snapshot")
	}
	snapshot := reset.Snapshot{AccountID: response.AccountID}
	summary := response.RateLimitResetCredits
	if summary == nil {
		return snapshot, nil
	}
	if summary.AvailableCount == nil || *summary.AvailableCount < 0 {
		return reset.Snapshot{}, errors.New("Codex returned an invalid earned-reset count")
	}
	snapshot.Available = summary.AvailableCount
	seen := make(map[string]bool, len(summary.Credits))
	for _, row := range summary.Credits {
		if row.Status != "available" || strings.TrimSpace(row.ID) == "" {
			continue
		}
		if seen[row.ID] {
			return reset.Snapshot{}, errors.New("Codex returned duplicate earned-reset IDs")
		}
		seen[row.ID] = true
		grant := reset.Grant{
			ID: row.ID, Kind: row.ResetType, Title: clean(row.Title), Description: clean(row.Description),
		}
		if row.ExpiresAt != nil && *row.ExpiresAt > 0 {
			grant.Expires = time.Unix(*row.ExpiresAt, 0).UTC()
		}
		snapshot.Grants = append(snapshot.Grants, grant)
	}
	if len(snapshot.Grants) > *snapshot.Available {
		return reset.Snapshot{}, errors.New("Codex returned inconsistent earned-reset details")
	}
	return snapshot, nil
}

func (c *client) Redeem(ctx context.Context, id, key string) (reset.Outcome, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(key) == "" {
		return "", errors.New("redemption requires a specific grant ID and idempotency key")
	}
	var response struct{ Outcome reset.Outcome }
	if err := c.call(ctx, consume, map[string]string{"creditId": id, "idempotencyKey": key}, &response); err != nil {
		return "", err
	}
	switch response.Outcome {
	case reset.Reset, reset.AlreadyRedeemed, reset.NothingToReset, reset.NoCredit:
		return response.Outcome, nil
	default:
		return "", errors.New("Codex returned an unknown redemption outcome")
	}
}

func clean(value string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, value)), " ")
}

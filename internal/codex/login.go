package codex

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
)

// SignIn lets the local Codex App Server handle ChatGPT browser authentication.
func SignIn(ctx context.Context, openBrowser func(context.Context, string) error) error {
	binary, err := Find()
	if err != nil {
		return ErrCLIMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	// Keep the process alive long enough to cancel a pending login on exit.
	processCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	c, err := startProcess(ctx, stop, appServerCommand(processCtx, binary))
	if err != nil {
		return err
	}
	defer c.Close()
	return c.signIn(ctx, openBrowser)
}

// SignOut removes the local Codex ChatGPT sign-in through the App Server.
func SignOut(ctx context.Context) error {
	binary, err := Find()
	if err != nil {
		return ErrCLIMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	processCtx, stop := context.WithCancel(ctx)
	c, err := startProcess(ctx, stop, appServerCommand(processCtx, binary))
	if err != nil {
		return err
	}
	defer c.Close()
	return c.signOut(ctx)
}

func (c *client) signOut(ctx context.Context) error {
	// ResetWatch uses managed ChatGPT sign-in. Preserve other Codex auth modes.
	if err := c.checkSignIn(ctx); err != nil {
		if errors.Is(err, ErrSignedOut) {
			return nil
		}
		return err
	}
	if err := c.call(ctx, "account/logout", nil, &struct{}{}); err != nil {
		return err
	}
	err := c.checkSignIn(ctx)
	if errors.Is(err, ErrSignedOut) {
		return nil
	}
	if err == nil {
		return errors.New("Codex still reports a ChatGPT sign-in")
	}
	return err
}

func (c *client) signIn(ctx context.Context, openBrowser func(context.Context, string) error) error {
	var login struct {
		Type    string
		LoginID string
		AuthURL string
	}
	if err := c.call(ctx, "account/login/start", map[string]string{"type": "chatgpt"}, &login); err != nil {
		return err
	}
	if login.LoginID == "" {
		return errors.New("Codex App Server returned no sign-in ID")
	}
	finished := false
	defer func() {
		if !finished {
			cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = c.call(cleanup, "account/login/cancel", map[string]string{"loginId": login.LoginID}, nil)
		}
	}()
	if login.Type != "chatgpt" || !officialLoginURL(login.AuthURL) {
		return errors.New("Codex App Server did not return an official ChatGPT sign-in URL")
	}
	if err := openBrowser(ctx, login.AuthURL); err != nil {
		return err
	}
	for {
		reply, err := c.receive(ctx)
		if err != nil {
			return err
		}
		if reply.Method != "account/login/completed" || len(reply.ID) != 0 {
			continue
		}
		var completion struct {
			LoginID string
			Success bool
		}
		if err := json.Unmarshal(reply.Params, &completion); err != nil || completion.LoginID != login.LoginID {
			continue
		}
		finished = true
		if !completion.Success {
			return errors.New("ChatGPT sign-in failed. Try connecting Codex again")
		}
		return c.checkSignIn(ctx)
	}
}

func officialLoginURL(target string) bool {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "openai.com" || strings.HasSuffix(host, ".openai.com") ||
		host == "chatgpt.com" || strings.HasSuffix(host, ".chatgpt.com")
}

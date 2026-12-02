package desktop

import (
	"context"
	"errors"
	"fmt"
	"html"
	"os/exec"
	"strings"
	"time"

	"resetwatch/internal/notice"
)

// Supported reports whether watcher and TUI desktop reminders are available.
func Supported() bool { return false }

func DetachConsole() {}

func Notify(ctx context.Context, message notice.Message) error {
	binary, err := exec.LookPath("notify-send")
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("notify-send is missing. Install your Linux distribution's libnotify tools")
	}
	if err != nil {
		return fmt.Errorf("locate notify-send: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body := html.EscapeString(strings.TrimSpace(message.Body + "\n" + message.Detail))
	command := exec.CommandContext(ctx, binary, "--app-name=ResetWatch", "--", message.Title, body)
	command.WaitDelay = time.Second
	output, err := command.CombinedOutput()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("send Linux notification: %w", ctx.Err())
	}
	return fmt.Errorf("notify-send failed. Run from a signed-in graphical desktop session. %w %s", err, strings.TrimSpace(string(output)))
}

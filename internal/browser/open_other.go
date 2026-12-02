//go:build !windows

package browser

import (
	"context"
	"os/exec"
	"runtime"
	"time"
)

func open(ctx context.Context, target string) error {
	command := "xdg-open"
	if runtime.GOOS == "darwin" {
		command = "open"
	}
	cmd := exec.Command(command, target)
	if err := cmd.Start(); err != nil {
		return err
	}
	// Some launchers wait for the browser to close. Give immediate failures
	// time to report, then let the user complete sign-in in the browser.
	result := make(chan error, 1)
	go func() { result <- cmd.Wait() }()
	timer := time.NewTimer(300 * time.Millisecond)
	defer timer.Stop()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

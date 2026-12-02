package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"resetwatch/internal/local"
)

func Watch(ctx context.Context, operation, home string) (Task, error) {
	userHome, err := os.UserHomeDir()
	if err != nil {
		return Task{}, err
	}
	w := launchdWatcher{
		dir:     filepath.Join(userHome, "Library", "LaunchAgents"),
		domain:  "gui/" + strconv.Itoa(os.Geteuid()),
		control: launchctl,
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	command := watchCommand{home: home}
	if operation == "status" {
		return w.apply(ctx, operation, command)
	}
	if os.Geteuid() == 0 {
		return Task{}, errors.New("manage the watcher from your normal macOS user account")
	}
	unlock, err := local.Store(home).Lock("watch-management")
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	if operation == "install" {
		command, err = resolveWatchCommand(home)
		if err != nil {
			return Task{}, err
		}
	}
	return w.apply(ctx, operation, command)
}

func launchctl(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "/bin/launchctl", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	data, err := cmd.CombinedOutput()
	out := strings.TrimSpace(string(data))
	if err != nil {
		if (args[0] == "print" || args[0] == "bootout") && strings.Contains(out, "Could not find service") {
			return out, errLaunchAgentMissing
		}
		return out, fmt.Errorf("launchctl %s: %w %s", args[0], err, out)
	}
	return out, nil
}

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

const linuxUnitMarker = "# Managed by ResetWatch\n"

type linuxWatcher struct {
	dir     string
	control func(context.Context, ...string) (string, error)
}

func Watch(ctx context.Context, operation, home string) (Task, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return Task{}, err
	}
	w := linuxWatcher{dir: filepath.Join(config, "systemd", "user"), control: systemctl}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if operation == "status" {
		return w.apply(ctx, operation, home, "")
	}
	if os.Geteuid() == 0 {
		return Task{}, errors.New("manage the watcher from your normal Linux user account")
	}
	unlock, err := local.Store(home).Lock("watch-management")
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	if operation != "install" {
		return w.apply(ctx, operation, home, "")
	}
	command, err := resolveWatchCommand(home)
	if err != nil {
		return Task{}, err
	}
	unit := renderLinuxUnit(command.executable, home, command.codexBin, command.codexHome, command.path)
	return w.apply(ctx, operation, home, unit)
}

func linuxUnitName(home string) string {
	return "resetwatch-" + watchProfileID(home) + ".service"
}

func renderLinuxUnit(executable, home, codexBin, codexHome, path string) string {
	quote := func(value string) string {
		return strconv.Quote(strings.ReplaceAll(value, "%", "%%"))
	}
	// The colon prefix preserves literal dollar signs in arguments.
	command := quote(":"+executable) + " run --background --home " + quote(home)
	if codexBin != "" {
		command += " --codex-bin " + quote(codexBin)
	}
	unit := linuxUnitMarker + "[Unit]\nDescription=ResetWatch sign-in watcher\n\n[Service]\n"
	unit += "ExecStart=" + command + "\nRestart=on-failure\nRestartSec=5s\n"
	if codexHome != "" {
		unit += "Environment=" + quote("CODEX_HOME="+codexHome) + "\n"
	}
	if path != "" {
		unit += "Environment=" + quote("PATH="+path) + "\n"
	}
	return unit + "\n[Install]\nWantedBy=default.target\n"
}

func (w linuxWatcher) apply(ctx context.Context, operation, home, unit string) (Task, error) {
	name := linuxUnitName(home)
	path := filepath.Join(w.dir, name)
	previous, err := readManagedWatchFile(path, linuxUnitMarker)
	if err != nil {
		return Task{}, err
	}
	if previous == "" {
		switch operation {
		case "status", "uninstall":
			return Task{}, nil
		}
	}
	before, err := w.inspect(ctx, name, path)
	if err != nil {
		return Task{}, err
	}
	switch operation {
	case "install":
		if err := writeWatchFile(path, unit); err != nil {
			return Task{}, err
		}
		err := w.run(ctx, []string{"daemon-reload"}, []string{"enable", name}, []string{"restart", name})
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			return Task{}, errors.Join(err, w.restore(cleanup, name, path, previous, before))
		}
		after, err := w.inspect(ctx, name, path)
		return after.task(), err
	case "uninstall":
		if err := w.run(ctx, []string{"disable", "--now", name}); err != nil {
			return Task{}, err
		}
		if err := os.Remove(path); err != nil {
			return Task{}, err
		}
		return Task{}, w.run(ctx, []string{"daemon-reload"})
	case "status":
		return before.task(), nil
	default:
		return Task{}, fmt.Errorf("unknown watcher operation %q", operation)
	}
}

type linuxUnitState struct {
	active, enabled string
}

func (u linuxUnitState) task() Task {
	switch {
	case u.active == "active":
		return Task{State: "Running"}
	case u.active == "failed":
		return Task{State: "Failed"}
	case u.enabled == "enabled":
		return Task{State: "Ready"}
	default:
		return Task{State: "Disabled"}
	}
}

func (w linuxWatcher) inspect(ctx context.Context, name, path string) (linuxUnitState, error) {
	var state linuxUnitState
	out, err := w.control(ctx, "show", "--property=LoadState,FragmentPath,ActiveState,UnitFileState", name)
	var loadState, fragment string
	for _, line := range strings.Split(out, "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "LoadState":
			loadState = value
		case "FragmentPath":
			fragment = value
		case "ActiveState":
			state.active = value
		case "UnitFileState":
			state.enabled = value
		}
	}
	if err != nil && loadState != "not-found" {
		return state, err
	}
	if loadState == "" {
		return state, errors.New("systemd returned no unit state")
	}
	if fragment != "" && filepath.Clean(fragment) != path {
		return state, fmt.Errorf("systemd already uses %s from a different unit file", name)
	}
	return state, nil
}

func (w linuxWatcher) restore(ctx context.Context, name, path, previous string, before linuxUnitState) error {
	if previous == "" {
		if err := w.run(ctx, []string{"disable", "--now", name}); err != nil {
			return fmt.Errorf("new unit remains installed. Retry watch uninstall: %w", err)
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		return w.run(ctx, []string{"daemon-reload"})
	}
	if err := writeWatchFile(path, previous); err != nil {
		return err
	}
	enable, start := "disable", "stop"
	if before.enabled == "enabled" {
		enable = "enable"
	}
	if before.active == "active" {
		start = "restart"
	}
	return w.run(ctx, []string{"daemon-reload"}, []string{enable, name}, []string{start, name})
}

func (w linuxWatcher) run(ctx context.Context, commands ...[]string) error {
	for _, args := range commands {
		if _, err := w.control(ctx, args...); err != nil {
			return err
		}
	}
	return nil
}

func systemctl(ctx context.Context, args ...string) (string, error) {
	command := append([]string{"--user", "--no-pager", "--no-ask-password"}, args...)
	data, err := exec.CommandContext(ctx, "systemctl", command...).CombinedOutput()
	out := strings.TrimSpace(string(data))
	if err != nil {
		return out, fmt.Errorf("systemctl --user %s: %w %s", args[0], err, out)
	}
	return out, nil
}

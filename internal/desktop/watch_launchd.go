package desktop

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const launchAgentMarker = xml.Header +
	"<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n" +
	"<!-- Managed by ResetWatch -->\n"

const LaunchAgentLogName = "watcher.log"

var errLaunchAgentMissing = errors.New("LaunchAgent is not loaded")

type launchdWatcher struct {
	dir, domain string
	control     func(context.Context, ...string) (string, error)
}

type launchdState struct {
	loaded bool
	task   Task
}

func launchAgentLabel(home string) string {
	return "com.resetwatch.watcher." + watchProfileID(home)
}

func renderLaunchAgent(label string, command watchCommand) string {
	args := []string{command.executable, "run", "--background", "--home", command.home}
	if command.codexBin != "" {
		args = append(args, "--codex-bin", command.codexBin)
	}
	var out strings.Builder
	out.WriteString(launchAgentMarker + "<plist version=\"1.0\">\n<dict>\n")
	stringEntry := func(key, value string) {
		fmt.Fprintf(&out, "<key>%s</key><string>%s</string>\n", key, html.EscapeString(value))
	}
	stringEntry("Label", label)
	out.WriteString("<key>ProgramArguments</key><array>\n")
	for _, arg := range args {
		fmt.Fprintf(&out, "<string>%s</string>\n", html.EscapeString(arg))
	}
	out.WriteString("</array>\n<key>RunAtLoad</key><true/>\n")
	out.WriteString("<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>\n")
	stringEntry("LimitLoadToSessionType", "Aqua")
	logPath := filepath.Join(command.home, LaunchAgentLogName)
	stringEntry("StandardOutPath", logPath)
	stringEntry("StandardErrorPath", logPath)
	if command.path != "" || command.codexHome != "" {
		out.WriteString("<key>EnvironmentVariables</key><dict>\n")
		if command.path != "" {
			stringEntry("PATH", command.path)
		}
		if command.codexHome != "" {
			stringEntry("CODEX_HOME", command.codexHome)
		}
		out.WriteString("</dict>\n")
	}
	out.WriteString("</dict>\n</plist>\n")
	return out.String()
}

func (w launchdWatcher) apply(ctx context.Context, operation string, command watchCommand) (Task, error) {
	label := launchAgentLabel(command.home)
	target := w.domain + "/" + label
	path := filepath.Join(w.dir, label+".plist")
	previous, err := readManagedWatchFile(path, launchAgentMarker)
	if err != nil {
		return Task{}, err
	}
	if previous == "" {
		if operation == "status" || operation == "uninstall" {
			return Task{}, nil
		}
	} else {
		var plist struct {
			XMLName xml.Name  `xml:"plist"`
			Dict    *struct{} `xml:"dict"`
		}
		if err := xml.Unmarshal([]byte(previous), &plist); err != nil || plist.Dict == nil {
			return Task{}, fmt.Errorf("refusing to change an invalid LaunchAgent: %s", path)
		}
	}
	before, err := w.inspect(ctx, target, path)
	if err != nil {
		return Task{}, err
	}
	if before.loaded && previous == "" {
		return Task{}, errors.New("a LaunchAgent is loaded without a managed plist")
	}
	switch operation {
	case "install":
		if err := prepareLaunchAgentLog(filepath.Join(command.home, LaunchAgentLogName)); err != nil {
			return Task{}, err
		}
		return w.install(ctx, target, path, previous, renderLaunchAgent(label, command), before.loaded)
	case "uninstall":
		if before.loaded {
			if err := w.stop(ctx, target, path); err != nil {
				return Task{}, err
			}
		}
		return Task{}, os.Remove(path)
	case "status":
		return before.task, nil
	default:
		return Task{}, fmt.Errorf("unknown watcher operation %q", operation)
	}
}

func (w launchdWatcher) install(ctx context.Context, target, path, previous, candidate string, wasLoaded bool) (Task, error) {
	if wasLoaded {
		if err := w.stop(ctx, target, path); err != nil {
			return Task{}, err
		}
	}
	if err := writeWatchFile(path, candidate); err != nil {
		if wasLoaded {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			_, restartErr := w.control(cleanup, "bootstrap", w.domain, path)
			err = errors.Join(err, restartErr)
		}
		return Task{}, err
	}
	if _, err := w.control(ctx, "bootstrap", w.domain, path); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return Task{}, errors.Join(err, w.restore(cleanup, target, path, previous, wasLoaded))
	}
	after, err := w.inspect(ctx, target, path)
	if err == nil && !after.loaded {
		err = errors.New("LaunchAgent was written but launchd did not report it loaded. Run resetwatch watch status")
	}
	return after.task, err
}

func (w launchdWatcher) restore(ctx context.Context, target, path, previous string, wasLoaded bool) error {
	current, err := w.inspect(ctx, target, path)
	if err == nil && current.loaded {
		err = w.stop(ctx, target, path)
	}
	if err != nil {
		return fmt.Errorf("could not roll back LaunchAgent. Retry watch uninstall: %w", err)
	}
	if previous == "" {
		return os.Remove(path)
	}
	if err := writeWatchFile(path, previous); err != nil {
		return err
	}
	if wasLoaded {
		_, err := w.control(ctx, "bootstrap", w.domain, path)
		return err
	}
	return nil
}

func (w launchdWatcher) stop(ctx context.Context, target, path string) error {
	if _, err := w.control(ctx, "bootout", target); err != nil && !errors.Is(err, errLaunchAgentMissing) {
		return err
	}
	for {
		state, err := w.inspect(ctx, target, path)
		if err != nil || !state.loaded {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (w launchdWatcher) inspect(ctx context.Context, target, path string) (launchdState, error) {
	out, err := w.control(ctx, "print", target)
	if errors.Is(err, errLaunchAgentMissing) {
		return launchdState{task: Task{State: "Stopped"}}, nil
	}
	if err != nil {
		return launchdState{}, err
	}
	var state, origin string
	lastExit, depth := 0, 0
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if depth == 1 {
			key, value, _ := strings.Cut(line, " = ")
			switch key {
			case "state":
				state = value
			case "path":
				origin = value
				continue
			case "last exit code":
				lastExit, _ = strconv.Atoi(value)
			}
		}
		if strings.HasSuffix(line, " = {") {
			depth++
		} else if line == "}" {
			depth--
		}
	}
	if origin == "" || state == "" {
		return launchdState{}, errors.New("launchctl returned no LaunchAgent path or state")
	}
	if filepath.Clean(origin) != path {
		return launchdState{}, fmt.Errorf("launchd already uses %s from a different plist", target)
	}
	task := Task{State: "Ready"}
	if state == "running" {
		task.State = "Running"
	} else if lastExit != 0 {
		task.State = "Failed"
	}
	return launchdState{loaded: true, task: task}, nil
}

func prepareLaunchAgentLog(path string) error {
	info, err := os.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to use a non-regular watcher log: %s", path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	log, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return log.Close()
}

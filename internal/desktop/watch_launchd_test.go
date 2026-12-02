package desktop

import (
	"context"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLaunchAgentKeepsArgumentsAndOnlyNeededEnvironment(t *testing.T) {
	command := watchCommand{
		executable: "/opt/Reset Watch & Tools/resetwatch", home: "/home/user/<profile>$",
		codexBin: "/opt/Codex Tools/codex", codexHome: "/home/user/auth\"profile",
		path: "/opt/Node Tools/bin:/usr/bin",
	}
	xmlText := renderLaunchAgent(launchAgentLabel(command.home), command)
	var parsed struct {
		XMLName xml.Name `xml:"plist"`
		Dict    struct {
			Args struct {
				Values []string `xml:"string"`
			} `xml:"array"`
		} `xml:"dict"`
	}
	err := xml.Unmarshal([]byte(xmlText), &parsed)
	want := []string{command.executable, "run", "--background", "--home", command.home, "--codex-bin", command.codexBin}
	if err != nil || !slices.Equal(parsed.Dict.Args.Values, want) {
		t.Fatalf("plist arguments = %q, err=%v, want %q", parsed.Dict.Args.Values, err, want)
	}
	for _, line := range []string{
		launchAgentMarker,
		"<key>PATH</key><string>/opt/Node Tools/bin:/usr/bin</string>",
		"<key>CODEX_HOME</key><string>/home/user/auth&#34;profile</string>",
		"<key>RunAtLoad</key><true/>",
		"<key>SuccessfulExit</key><false/>",
		"<key>LimitLoadToSessionType</key><string>Aqua</string>",
	} {
		if !strings.Contains(xmlText, line) {
			t.Errorf("LaunchAgent missing %q in %s", line, xmlText)
		}
	}
}

func TestLaunchAgentStatus(t *testing.T) {
	for _, tt := range []struct {
		name, output, state string
		err                 error
		bad                 bool
	}{
		{"running", printedLaunchAgent("/owned.plist", "running", "0"), "Running", nil, false},
		{"failed", printedLaunchAgent("/owned.plist", "not running", "7"), "Failed", nil, false},
		{"inactive", printedLaunchAgent("/owned.plist", "not running", "0"), "Ready", nil, false},
		{"missing", "", "Stopped", errLaunchAgentMissing, false},
		{"unavailable", "", "", errors.New("no GUI session"), true},
		{"wrong file", printedLaunchAgent("/foreign.plist", "running", "0"), "", nil, true},
		{"invalid output", "unexpected output", "", nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := launchdWatcher{control: func(context.Context, ...string) (string, error) { return tt.output, tt.err }}
			state, err := w.inspect(t.Context(), "gui/501/example", filepath.Clean("/owned.plist"))
			if (err != nil) != tt.bad || state.task.State != tt.state {
				t.Fatalf("inspect = %+v, %v", state, err)
			}
		})
	}
}

func TestLaunchAgentLifecycle(t *testing.T) {
	command := watchCommand{home: t.TempDir(), executable: "/opt/resetwatch"}
	label := launchAgentLabel(command.home)
	f := launchctlFixture{path: filepath.Join(t.TempDir(), label+".plist")}
	w := launchdWatcher{dir: filepath.Dir(f.path), domain: "gui/501", control: f.control}
	for _, step := range []struct{ op, state string }{
		{"status", ""}, {"install", "Running"}, {"install", "Running"},
		{"status", "Running"}, {"uninstall", ""}, {"uninstall", ""}, {"status", ""},
	} {
		task, err := w.apply(t.Context(), step.op, command)
		if err != nil || task.State != step.state {
			t.Fatalf("%s = %+v, %v", step.op, task, err)
		}
	}
	want := []string{"print", "bootstrap", "print", "print", "bootout", "print", "bootstrap", "print", "print", "print", "bootout", "print"}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("launchctl calls = %v, want %v", f.calls, want)
	}
	if _, err := os.Stat(f.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("uninstall left the plist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(command.home, LaunchAgentLogName)); err != nil {
		t.Fatalf("missing watcher log: %v", err)
	}
}

func TestLaunchAgentRollbackRestoresPriorFileAndJob(t *testing.T) {
	for _, installed := range []bool{false, true} {
		command := watchCommand{home: t.TempDir(), executable: "/opt/resetwatch"}
		label := launchAgentLabel(command.home)
		f := launchctlFixture{path: filepath.Join(t.TempDir(), label+".plist"), loaded: installed, failBootstrap: true}
		w := launchdWatcher{dir: filepath.Dir(f.path), domain: "gui/501", control: f.control}
		previous := ""
		if installed {
			previous = renderLaunchAgent(label, watchCommand{home: command.home, executable: "/opt/previous-resetwatch"})
			if err := writeWatchFile(f.path, previous); err != nil {
				t.Fatal(err)
			}
		}
		_, err := w.apply(t.Context(), "install", command)
		if err == nil || !strings.Contains(err.Error(), "fixture bootstrap failure") {
			t.Fatalf("install error = %v", err)
		}
		final, err := readManagedWatchFile(f.path, launchAgentMarker)
		if err != nil || final != previous || f.loaded != installed {
			t.Fatalf("rollback loaded=%t, want %t; file restored=%t, err=%v", f.loaded, installed, final == previous, err)
		}
	}
}

func TestLaunchAgentRefusesUnmanagedOrMalformedFile(t *testing.T) {
	command := watchCommand{home: t.TempDir()}
	dir := t.TempDir()
	path := filepath.Join(dir, launchAgentLabel(command.home)+".plist")
	w := launchdWatcher{dir: dir, control: func(context.Context, ...string) (string, error) {
		t.Fatal("called launchctl for an unowned or invalid plist")
		return "", nil
	}}
	for _, data := range []string{"<plist><dict/></plist>", launchAgentMarker + "<plist><dict>"} {
		if err := writeWatchFile(path, data); err != nil {
			t.Fatal(err)
		}
		for _, op := range []string{"install", "uninstall"} {
			if _, err := w.apply(t.Context(), op, command); err == nil {
				t.Fatalf("%s accepted an unowned or invalid plist", op)
			}
		}
	}
}

func printedLaunchAgent(path, state, exit string) string {
	return "gui/501/example = {\n\tpath = " + path + "\n\tstate = " + state +
		"\n\tproperties = {\n\t\tpath = unrelated nested path\n\t}\n\tlast exit code = " + exit + "\n}"
}

type launchctlFixture struct {
	path                  string
	loaded, failBootstrap bool
	calls                 []string
}

func (f *launchctlFixture) control(_ context.Context, args ...string) (string, error) {
	f.calls = append(f.calls, args[0])
	switch args[0] {
	case "print":
		if f.loaded {
			return printedLaunchAgent(f.path, "running", "0"), nil
		}
		return "", errLaunchAgentMissing
	case "bootstrap":
		if len(args) != 3 || args[1] != "gui/501" || args[2] != f.path {
			return "", errors.New("wrong bootstrap arguments")
		}
		if _, err := os.Stat(f.path); err != nil {
			return "", err
		}
		f.loaded = true
		if f.failBootstrap {
			f.failBootstrap = false
			return "", errors.New("fixture bootstrap failure")
		}
	case "bootout":
		f.loaded = false
	default:
		return "", errors.New("unexpected launchctl command")
	}
	return "", nil
}

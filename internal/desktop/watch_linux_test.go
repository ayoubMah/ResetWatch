package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLinuxUnitPreservesPaths(t *testing.T) {
	unit := renderLinuxUnit("/opt/Reset Watch/resetwatch", "/home/user/$grants%/data",
		"/opt/Node Tools/codex", "/home/user/auth\"profile", "/opt/Node Tools/bin:/usr/bin")
	for _, line := range []string{
		linuxUnitMarker,
		`ExecStart=":/opt/Reset Watch/resetwatch" run --background --home "/home/user/$grants%%/data" --codex-bin "/opt/Node Tools/codex"`,
		`Environment="CODEX_HOME=/home/user/auth\"profile"`,
		`Environment="PATH=/opt/Node Tools/bin:/usr/bin"`,
		"Restart=on-failure",
		"WantedBy=default.target",
	} {
		if !strings.Contains(unit, line) {
			t.Errorf("unit missing %q in %s", line, unit)
		}
	}
	if strings.Contains(unit, "--notify") || strings.Contains(unit, "--auto-redeem-codex") {
		t.Fatal("unit must use saved redemption settings and Linux background mode")
	}
	if linuxUnitName("/home/User") == linuxUnitName("/home/user") {
		t.Fatal("different Linux profiles share a unit")
	}
}

func TestLinuxWatcherLifecycle(t *testing.T) {
	home, dir := "/home/user/ResetWatch", t.TempDir()
	path := filepath.Join(dir, linuxUnitName(home))
	unit := renderLinuxUnit("/opt/resetwatch", home, "", "", "")
	active := false
	var calls []string
	w := linuxWatcher{dir: dir, control: func(_ context.Context, args ...string) (string, error) {
		calls = append(calls, args[0])
		switch args[0] {
		case "show":
			if active {
				return "LoadState=loaded\nFragmentPath=" + path + "\nActiveState=active\nUnitFileState=enabled", nil
			}
			return "LoadState=not-found", nil
		case "restart":
			if data, err := os.ReadFile(path); err != nil || string(data) != unit {
				t.Fatalf("restarted before installing unit: %s %v", data, err)
			}
			active = true
		case "disable":
			if len(args) != 3 || args[1] != "--now" {
				t.Fatalf("uninstall did not stop the watcher: %v", args)
			}
			active = false
		}
		return "", nil
	}}
	for _, step := range []struct{ op, state string }{
		{"status", ""}, {"install", "Running"}, {"install", "Running"},
		{"status", "Running"}, {"uninstall", ""}, {"uninstall", ""}, {"status", ""},
	} {
		task, err := w.apply(t.Context(), step.op, home, unit)
		if err != nil || task.State != step.state {
			t.Fatalf("%s returned %+v, %v", step.op, task, err)
		}
	}
	if want := []string{"show", "daemon-reload", "enable", "restart", "show",
		"show", "daemon-reload", "enable", "restart", "show", "show",
		"show", "disable", "daemon-reload"}; !slices.Equal(calls, want) {
		t.Fatalf("systemctl calls = %v, want %v", calls, want)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("uninstall left the unit file: %v", err)
	}
}

func TestFailedLinuxInstallRestoresPriorUnit(t *testing.T) {
	for _, previous := range []string{"", linuxUnitMarker + "previous configuration\n"} {
		dir := t.TempDir()
		home := "/home/user/resetwatch"
		path := filepath.Join(dir, linuxUnitName(home))
		if previous != "" {
			if err := os.WriteFile(path, []byte(previous), 0600); err != nil {
				t.Fatal(err)
			}
		}
		failed := false
		w := linuxWatcher{dir: dir, control: func(_ context.Context, args ...string) (string, error) {
			switch args[0] {
			case "show":
				if previous != "" {
					return "LoadState=loaded\nActiveState=active\nUnitFileState=enabled", nil
				}
				return "LoadState=not-found", nil
			case "restart":
				if !failed {
					failed = true
					return "", errors.New("fixture start failed")
				}
				if restored, err := os.ReadFile(path); err != nil || string(restored) != previous {
					t.Fatalf("restarted with the wrong previous unit: %s %v", restored, err)
				}
			}
			return "", nil
		}}
		if _, err := w.apply(t.Context(), "install", home, linuxUnitMarker+"new"); err == nil || !strings.Contains(err.Error(), "fixture start failed") {
			t.Fatalf("missing start failure: %v", err)
		}
		final, err := readManagedWatchFile(path, linuxUnitMarker)
		if err != nil || final != previous {
			t.Fatalf("rollback file = %q, err=%v, want %q", final, err, previous)
		}
	}
}

func TestLinuxWatcherRefusesUnownedUnitFile(t *testing.T) {
	home, dir := "/home/user/resetwatch", t.TempDir()
	path := filepath.Join(dir, linuxUnitName(home))
	if err := os.WriteFile(path, []byte("[Service]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w := linuxWatcher{dir: dir, control: func(context.Context, ...string) (string, error) {
		t.Fatal("called systemctl for an unowned unit")
		return "", nil
	}}
	for _, op := range []string{"install", "uninstall"} {
		if _, err := w.apply(t.Context(), op, home, linuxUnitMarker); err == nil {
			t.Fatalf("%s accepted an unowned unit", op)
		}
	}
}

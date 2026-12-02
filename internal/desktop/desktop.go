// Package desktop connects ResetWatch to desktop services.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"runtime"

	"resetwatch/internal/notice"
)

var ErrUnsupported = errors.New("desktop reminders are available on Windows")
var ErrWatcherUnsupported = errors.New("installed watchers are available on Windows, Linux, and macOS")

func WatcherSupported() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin"
}

func TestNotification(ctx context.Context) error {
	if runtime.GOOS == "linux" {
		return Notify(ctx, notice.Message{
			Title: "Test notification",
			Body:  "This is a ResetWatch sample notification.",
		})
	}
	return Notify(ctx, notice.Message{
		Title:  "Test notification",
		Body:   "Desktop reminders are ready.",
		Detail: "ResetWatch will use this format for deadline alerts.",
	})
}

type Task struct {
	State      string `json:"state"`
	LastResult int64  `json:"lastResult"`
}

func (t Task) String() string {
	switch t.State {
	case "":
		return "Not installed. Run resetwatch watch install."
	case "Running":
		return "Running."
	case "Disabled":
		return "Installed but disabled. Run resetwatch watch install to enable it."
	case "Ready":
		if t.LastResult != 0 && t.LastResult != 267011 { // SCHED_S_TASK_HAS_NOT_RUN
			return fmt.Sprintf("Installed, currently stopped (last result 0x%X). Run resetwatch watch install to restart it.", t.LastResult)
		}
		return "Installed. Starts at sign-in."
	case "Failed":
		return "Installed, but the watcher failed. Run resetwatch watch install to retry."
	default:
		return "Installed. Watcher state: " + t.State + "."
	}
}

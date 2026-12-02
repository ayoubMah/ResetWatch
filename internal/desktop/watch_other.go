//go:build !windows && !linux

package desktop

import "context"

func Watch(context.Context, string, string) (Task, error) {
	return Task{}, ErrWatcherUnsupported
}

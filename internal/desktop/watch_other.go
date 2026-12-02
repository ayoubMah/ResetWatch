//go:build !windows && !linux && !darwin

package desktop

import "context"

func Watch(context.Context, string, string) (Task, error) {
	return Task{}, ErrWatcherUnsupported
}

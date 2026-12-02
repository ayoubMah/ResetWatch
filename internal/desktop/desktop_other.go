//go:build !windows

package desktop

import (
	"context"

	"resetwatch/internal/notice"
)

func Supported() bool { return false }

func Notify(context.Context, notice.Message) error { return ErrUnsupported }

func DetachConsole() {}

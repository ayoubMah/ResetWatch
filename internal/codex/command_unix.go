//go:build !windows

package codex

import (
	"context"
	"os/exec"
)

func appServerCommand(ctx context.Context, binary string) *exec.Cmd {
	return exec.CommandContext(ctx, binary, "app-server", "--listen", "stdio://")
}

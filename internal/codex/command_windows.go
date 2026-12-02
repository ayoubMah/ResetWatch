package codex

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func appServerCommand(ctx context.Context, binary string) *exec.Cmd {
	ext := strings.ToLower(filepath.Ext(binary))
	if ext != ".cmd" && ext != ".bat" {
		cmd := exec.CommandContext(ctx, binary, "app-server", "--listen", "stdio://")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		return cmd
	}
	// npm installs a batch shim on Windows. The fixed command leaves argument
	// parsing to cmd.exe and passes the resolved shim path through the environment.
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	cmd := exec.CommandContext(ctx, shell)
	cmd.Env = append(os.Environ(), "RESETWATCH_CODEX_SHIM="+binary)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `cmd.exe /d /v:off /s /c ""%RESETWATCH_CODEX_SHIM%" app-server --listen stdio://"`,
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	return cmd
}

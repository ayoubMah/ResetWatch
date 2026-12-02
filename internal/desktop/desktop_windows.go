package desktop

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"

	"resetwatch/internal/codex"
)

//go:embed task.ps1
var taskScript string

var freeConsole = windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole")

func Supported() bool { return true }

func DetachConsole() { freeConsole.Call() }

func Watch(ctx context.Context, operation, home string) (Task, error) {
	var executable, arguments string
	if operation == "install" {
		var err error
		executable, err = os.Executable()
		if err != nil {
			return Task{}, fmt.Errorf("resolve ResetWatch executable: %w", err)
		}
		var codexPath string
		if path, err := codex.Find(); err == nil {
			codexPath, err = filepath.Abs(path)
			if err != nil {
				return Task{}, err
			}
		}
		arguments = taskArguments(home, codexPath)
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(home))))
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	result, err := powershell(ctx, taskScript,
		"RESETWATCH_TASK_OPERATION="+operation,
		fmt.Sprintf("RESETWATCH_TASK_NAME=ResetWatch-%x", sum[:8]),
		"RESETWATCH_TASK_EXE="+executable,
		"RESETWATCH_TASK_ARGS="+arguments,
	)
	if err != nil {
		return Task{}, fmt.Errorf("Windows Task Scheduler: %w", err)
	}
	var task Task
	if err := json.Unmarshal([]byte(result), &task); err != nil {
		return Task{}, fmt.Errorf("read Task Scheduler status: %w", err)
	}
	return task, nil
}

func taskArguments(home, codexPath string) string {
	args := "run --notify --background --home " + syscall.EscapeArg(home)
	if codexPath != "" {
		args += " --codex-bin " + syscall.EscapeArg(codexPath)
	}
	return args
}

func powershell(ctx context.Context, script string, variables ...string) (string, error) {
	path := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-STA",
		"-EncodedCommand", encodeScript(script))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(), variables...)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if exit, ok := err.(*exec.ExitError); ok {
			if details := strings.TrimSpace(string(exit.Stderr)); details != "" {
				return "", fmt.Errorf("%s", details)
			}
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func encodeScript(script string) string {
	chars := utf16.Encode([]rune(script))
	data := make([]byte, len(chars)*2)
	for i, char := range chars {
		binary.LittleEndian.PutUint16(data[i*2:], char)
	}
	return base64.StdEncoding.EncodeToString(data)
}

package codex

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsBatchShim(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "with spaces")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "codex.cmd")
	shim := "@echo off\r\nif not \"%1 %2 %3\"==\"app-server --listen stdio://\" exit /b 2\r\n\"%RESETWATCH_FIXTURE_EXE%\" -test.run=TestStdioFixture\r\n"
	if err := os.WriteFile(path, []byte(shim), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RESETWATCH_STDIO_FIXTURE", "zero")
	t.Setenv("RESETWATCH_FIXTURE_EXE", os.Args[0])
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	session, err := openProcess(ctx, cancel, appServerCommand(ctx, path))
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	snapshot, err := session.Read(ctx)
	if err != nil || !snapshot.Complete() || *snapshot.Available != 0 {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
}

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"resetwatch/internal/reset"
)

func TestLinuxNotifyTestUsesNoProviderOrProfile(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "notify-send"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(t.TempDir(), "unused")
	t.Setenv("RESETWATCH_HOME", profile)
	var out bytes.Buffer
	if err := execute(t.Context(), []string{"notify", "test"}, &out, func(context.Context) (reset.Session, error) {
		t.Fatal("the test alert opened a provider")
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Test notification sent.") {
		t.Fatalf("output = %q", &out)
	}
	if _, err := os.Stat(profile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("test alert touched the profile: %v", err)
	}
}

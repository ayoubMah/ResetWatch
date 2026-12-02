package local

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLockIsExclusiveAndReleases(t *testing.T) {
	store := Store(t.TempDir())
	if active, err := store.InUse("watcher"); active || err != nil {
		t.Fatalf("new watcher: active=%v err=%v", active, err)
	}
	unlock, err := store.Lock("watcher")
	if err != nil {
		t.Fatal(err)
	}
	if active, err := store.InUse("watcher"); !active || err != nil {
		t.Fatalf("locked watcher: active=%v err=%v", active, err)
	}
	if second, err := store.Lock("watcher"); err == nil {
		second()
		t.Fatal("second watcher acquired the lock")
	}
	unlock()
	third, err := store.Lock("watcher")
	if err != nil {
		t.Fatal(err)
	}
	third()
}

func TestDashboardReadsWhileWatcherReplacesState(t *testing.T) {
	store := Store(t.TempDir())
	if err := store.Save(State{}); err != nil {
		t.Fatal(err)
	}
	var reader sync.WaitGroup
	reader.Add(1)
	go func() {
		defer reader.Done()
		for i := 0; i < 50; i++ {
			if _, err := store.State(); err != nil {
				t.Error(err)
			}
		}
	}()
	for i := 0; i < 25; i++ {
		if err := store.Save(State{History: []Action{{Text: "fixture action"}}}); err != nil {
			t.Error(err)
		}
	}
	reader.Wait()
}

func TestReplacePreservesConfigAndRejectsUnreadableState(t *testing.T) {
	store := Store(t.TempDir())
	if err := store.Configure(func(cfg *Config) { cfg.Claude = true }); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2090, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.Configure(func(cfg *Config) { cfg.ClaudeExpiry = when }); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Config()
	if err != nil || !cfg.Codex || !cfg.Claude || !cfg.ClaudeExpiry.Equal(when) {
		t.Fatalf("config=%+v err=%v", cfg, err)
	}
	if err := os.WriteFile(filepath.Join(string(store), "state.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.State(); err == nil {
		t.Fatal("corrupt state read as empty")
	}
}

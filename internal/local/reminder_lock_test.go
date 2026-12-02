package local

import (
	"testing"
	"time"
)

func TestReminderLockWaitsForTransientStatusProbe(t *testing.T) {
	store := Store(t.TempDir())
	releaseProbe, err := store.Lock(ReminderLock)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseProbe()
	result := make(chan error, 1)
	go func() {
		unlock, err := store.LockReminders(t.Context())
		if err == nil {
			unlock()
		}
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("watcher exited while status probe held the lock: %v", err)
	case <-time.After(45 * time.Millisecond):
	}
	releaseProbe()
	if err := <-result; err != nil {
		t.Fatalf("watcher could not start after the probe: %v", err)
	}
}

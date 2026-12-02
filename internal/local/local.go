// Package local stores ResetWatch configuration and watcher state on this machine.
package local

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/gofrs/flock"

	"resetwatch/internal/reset"
)

type Store string

const ReminderLock = "desktop-reminders"

func Open() (Store, error) {
	dir := os.Getenv("RESETWATCH_HOME")
	if dir == "" {
		base := os.Getenv("LOCALAPPDATA")
		if runtime.GOOS != "windows" || base == "" {
			var err error
			base, err = os.UserConfigDir()
			if err != nil {
				return "", err
			}
		}
		dir = filepath.Join(base, "resetwatch")
	}
	absolute, err := filepath.Abs(dir)
	return Store(absolute), err
}

type Config struct {
	Codex           bool      `json:"codexEnabled"`
	Claude          bool      `json:"claudeEnabled"`
	ClaudeExpiry    time.Time `json:"claudeExpiry,omitempty"`
	AutoRedeemCodex bool      `json:"autoRedeemCodex,omitempty"`
}

func ParseExpiry(value string) (time.Time, error) {
	deadline, err := time.Parse(time.RFC3339, value)
	if err != nil || deadline.IsZero() {
		return time.Time{}, errors.New("enter an RFC3339 expiry with a timezone offset, for example 2026-12-15T20:00:00+01:00")
	}
	return deadline, nil
}

type Entry struct {
	Grant        reset.Grant `json:"grant"`
	SeenAt       time.Time   `json:"seenAt,omitzero"`
	AccountID    string      `json:"accountId,omitempty"`
	Key          string      `json:"idempotencyKey,omitempty"`
	Status       string      `json:"status,omitempty"`
	Tries        int         `json:"tries,omitempty"`
	RetryAt      time.Time   `json:"retryAt,omitempty"`
	Reminded     bool        `json:"reminded,omitempty"`
	Notified     bool        `json:"notified,omitempty"`
	DeadlineSeen bool        `json:"deadlineSeen,omitempty"`
}

const (
	Retrying = "retrying"
	Waiting  = "noEligibleWindow"
	Pending  = "verificationPending"
	Verified = "verified"
	NoCredit = "noCredit"
)

func (e Entry) Finished() bool {
	return e.Status == Verified || e.Status == Pending || e.Status == NoCredit
}

type Action struct {
	At          time.Time `json:"at"`
	Provider    string    `json:"provider"`
	Text        string    `json:"text"`
	Kind        string    `json:"kind,omitempty"`
	GrantExpiry time.Time `json:"grantExpiry,omitzero"`
}

const CodexRedemptionVerified = "codexRedemptionVerified"

type State struct {
	Codex          map[string]Entry `json:"codex"`
	ClaudeExpiry   time.Time        `json:"claudeExpiry,omitempty"`
	ClaudeStage    string           `json:"claudeStage,omitempty"`
	ClaudeNotified bool             `json:"claudeNotified,omitempty"`
	History        []Action         `json:"history,omitempty"`
	CodexCheckedAt time.Time        `json:"codexCheckedAt,omitzero"`
}

func (s State) SeenInLastCodexCheck(entry Entry) bool {
	return s.CodexCheckedAt.IsZero() || entry.SeenAt.Equal(s.CodexCheckedAt)
}

func (s Store) Config() (Config, error) {
	config := Config{Codex: true}
	err := s.read("config.json", &config)
	return config, err
}

func (s Store) HasProfile() (bool, error) {
	for _, name := range []string{"config.json", "state.json"} {
		_, err := os.Stat(filepath.Join(string(s), name))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func (s Store) CreateProfile(config Config) error {
	unlock, err := s.Lock("config")
	if err != nil {
		return err
	}
	defer unlock()
	exists, err := s.HasProfile()
	if err != nil {
		return err
	}
	if exists {
		return errors.New("a local profile already exists. Press Esc and refresh to load it")
	}
	return s.write("config.json", config)
}

func (s Store) Configure(change func(*Config)) error {
	unlock, err := s.Lock("config")
	if err != nil {
		return err
	}
	defer unlock()
	config, err := s.Config()
	if err != nil {
		return err
	}
	change(&config)
	return s.write("config.json", config)
}

func (s Store) State() (State, error) {
	var state State
	err := s.read("state.json", &state)
	if state.Codex == nil {
		state.Codex = make(map[string]Entry)
	}
	return state, err
}

func (s Store) Save(state State) error {
	return s.write("state.json", state)
}

func (s Store) Lock(name string) (func(), error) {
	return s.lock(name, nil)
}

// LockCodexAction serializes the watcher's Codex session and sign-out for one profile.
func (s Store) LockCodexAction(ctx context.Context) (func(), error) {
	return s.lock("codex-action", ctx)
}

// LockReminders tolerates a short-lived status probe while starting a watcher.
func (s Store) LockReminders(ctx context.Context) (func(), error) {
	wait, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	return s.lock(ReminderLock, wait)
}

func (s Store) lock(name string, wait context.Context) (func(), error) {
	if err := os.MkdirAll(string(s), 0700); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(string(s), name+".lock"))
	var ok bool
	var err error
	if wait == nil {
		ok, err = lock.TryLock()
	} else {
		ok, err = lock.TryLockContext(wait, 20*time.Millisecond)
	}
	if err != nil {
		lock.Close()
		return nil, fmt.Errorf("lock %s: %w", name, err)
	}
	if !ok {
		lock.Close()
		return nil, fmt.Errorf("another ResetWatch process holds the %s lock", name)
	}
	return func() { lock.Close() }, nil
}

// InUse probes an existing lock without creating a local data directory or file.
func (s Store) InUse(name string) (bool, error) {
	lock := flock.New(filepath.Join(string(s), name+".lock"), flock.SetFlag(os.O_RDWR))
	defer lock.Close()
	acquired, err := lock.TryLock()
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return !acquired, err
}

func (s Store) read(name string, target any) error {
	data, err := readFile(filepath.Join(string(s), name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' {
		return fmt.Errorf("read %s: expected a JSON object", name)
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	return nil
}

func (s Store) write(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(string(s), 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(string(s), name+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(append(data, '\n'))
	if writeErr == nil {
		writeErr = temp.Sync()
	}
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return replace(temp.Name(), filepath.Join(string(s), name))
}

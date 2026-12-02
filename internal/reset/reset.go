// Package reset defines the provider contract used by the watcher.
package reset

import (
	"context"
	"time"
)

type Grant struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Expires     time.Time `json:"expires"`
}

const CodexRateLimits = "codexRateLimits"

type Snapshot struct {
	Available *int
	Grants    []Grant
	AccountID string
}

func (s Snapshot) Complete() bool {
	return s.Available != nil && *s.Available == len(s.Grants)
}

func (s Snapshot) Has(id string) bool {
	for _, grant := range s.Grants {
		if grant.ID == id {
			return true
		}
	}
	return false
}

type Outcome string

const (
	Reset           Outcome = "reset"
	AlreadyRedeemed Outcome = "alreadyRedeemed"
	NothingToReset  Outcome = "nothingToReset"
	NoCredit        Outcome = "noCredit"
)

type Session interface {
	Read(ctx context.Context) (Snapshot, error)
	Redeem(ctx context.Context, grantID, key string) (Outcome, error)
	Close()
}

type Open func(ctx context.Context) (Session, error)

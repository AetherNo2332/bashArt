// Package api is the only public surface of capability/audit: an append-only
// administrative audit ledger. There is deliberately no update or delete
// operation — the contract makes rewrite impossible to express.
package api

import (
	"context"
	"time"
)

// Recorder appends entries and pages them back. Append-only by construction.
type Recorder interface {
	// Append validates, redacts and writes one entry.
	Append(ctx context.Context, entry Entry) error
	// Query returns one page plus the total number of matches.
	Query(ctx context.Context, filter Filter) ([]Entry, int64, error)
}

// Entry is one audit record.
type Entry struct {
	ID          string            `json:"id"`
	ActorUserID string            `json:"actor_user_id"`
	Action      string            `json:"action"`
	TargetType  string            `json:"target_type"`
	TargetID    string            `json:"target_id"`
	Summary     string            `json:"summary"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
}

// Filter is the read-side query. Zero values mean "any".
type Filter struct {
	ActorUserID string
	Action      string
	TargetType  string
	TargetID    string
	Limit       int
	Offset      int
}

// MaxPageLimit is the hard read cap: an audit query never streams the whole table.
const MaxPageLimit = 100

// DefaultPageLimit is applied when the caller leaves Limit unset.
const DefaultPageLimit = 50

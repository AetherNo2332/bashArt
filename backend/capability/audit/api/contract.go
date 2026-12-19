// Package api is the only public surface of capability/audit: an append-only
// administrative audit ledger. There is deliberately no update or delete
// operation — the contract makes rewrite impossible to express.
package api

import (
	"context"
	"time"

	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Recorder appends entries and pages them back. Append-only by construction.
type Recorder interface {
	// Append validates, redacts and writes one entry.
	Append(ctx context.Context, entry Entry) error
	// AppendTx validates, redacts and writes one entry through the caller's
	// open transaction. A failure makes the whole caller transaction roll back.
	AppendTx(ctx context.Context, txn tx.Tx, entry Entry) error
	// Query returns one page plus the total number of matches.
	Query(ctx context.Context, filter Filter) ([]Entry, int64, error)
}

// Entry is one audit record. It is an alias of the neutral foundation shape so
// a governance capability's api/ contract can accept the Sink interface without
// importing another capability's api (G2).
type Entry = auditmodel.Entry

// Filter is the read-side query. Zero values mean "any".
type Filter struct {
	ActorUserID string
	Action      string
	TargetType  string
	TargetID    string
	Reason      string
	// Result is the authentication outcome recorded in metadata ("success" /
	// "failure"). Zero means any outcome.
	Result string
	// IP, UserAgent and SessionRef are request fingerprint fields carried in
	// metadata; zero values mean any.
	IP         string
	UserAgent  string
	SessionRef string
	// From and To bound the created_at instant range. A zero endpoint is open.
	From  time.Time
	To    time.Time
	Limit int
	Offset int
}

// MaxPageLimit is the hard read cap: an audit query never streams the whole table.
const MaxPageLimit = 100

// DefaultPageLimit is applied when the caller leaves Limit unset.
const DefaultPageLimit = 50

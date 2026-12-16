package api

import (
	"context"
	"time"

	"bashart/backend/foundation/tx"
)

// Journal is the persistence port this capability needs. It is declared here,
// implemented by capability/audit/store and injected by assembly/ — the domain
// never imports its store.
type Journal interface {
	Insert(ctx context.Context, entry Entry) error
	InsertTx(ctx context.Context, txn tx.Tx, entry Entry) error
	Page(ctx context.Context, filter Filter) ([]Entry, int64, error)
}

// Deps is the complete dependency statement of the audit capability: one port
// and three pure functions, no option bag, no post-construction injection.
type Deps struct {
	Journal Journal
	// Now is injected so entry timestamps are deterministic in tests.
	Now func() time.Time
	// NewID mints the entry identity (UUIDv7 in production).
	NewID func() (string, error)
	// Redact scrubs metadata before it is persisted. When nil, keys that look
	// sensitive are replaced by the built-in rule.
	Redact func(map[string]string) map[string]string
}

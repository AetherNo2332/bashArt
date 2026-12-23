// axis: audit.journal | root: Store

// Package journal enforces one invariant: an audit entry is valid, redacted and
// append-only. It is the only place that decides what a stored entry looks like.
package journal

import (
	"context"
	"time"

	"bashart/backend/capability/audit/api"
	"bashart/backend/capability/audit/journal/internal"
	"bashart/backend/foundation/tx"
)

// Store is the journal's own narrow persistence port: it is deliberately not
// api.Journal, because ports declared in api/deps.go are injected by assembly/
// only (G3). Assembly passes the api.Journal implementation straight in.
type Store interface {
	Insert(ctx context.Context, entry api.Entry) error
	InsertTx(ctx context.Context, txn tx.Tx, entry api.Entry) error
	Page(ctx context.Context, filter api.Filter) ([]api.Entry, int64, error)
}

// Deps is the journal's own dependency statement: the store port plus three
// injected pure functions (clock, id, redactor).
type Deps struct {
	Store  Store
	Now    func() time.Time
	NewID  func() (string, error)
	Redact func(map[string]string) map[string]string
}

// T is the concurrency-safe journal facade.
type T struct {
	store  Store
	now    func() time.Time
	newID  func() (string, error)
	redact func(map[string]string) map[string]string
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Store == nil {
		return nil, api.ErrInvalidEntry
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, api.ErrInvalidEntry
	}
	return &T{store: deps.Store, now: deps.Now, newID: deps.NewID, redact: deps.Redact}, nil
}

// Append validates, redacts and stores one entry.
func (t *T) Append(ctx context.Context, entry api.Entry) error {
	return t.appendWith(ctx, entry, func(prepared api.Entry) error {
		return t.store.Insert(ctx, prepared)
	})
}

// AppendTx validates, redacts and stores one entry through the caller's open
// transaction. The store owns commit and rollback; an error returned here
// reaches that store callback and rolls the caller's work back with it.
func (t *T) AppendTx(ctx context.Context, txn tx.Tx, entry api.Entry) error {
	if txn == nil {
		return api.ErrInvalidEntry
	}
	return t.appendWith(ctx, entry, func(prepared api.Entry) error {
		return t.store.InsertTx(ctx, txn, prepared)
	})
}

func (t *T) appendWith(ctx context.Context, entry api.Entry, store func(api.Entry) error) error {
	id, err := t.newID()
	if err != nil {
		return err
	}
	prepared, err := internal.Prepare(entry, t.now(), id, t.redact)
	if err != nil {
		return err
	}
	if err := store(prepared); err != nil {
		return internal.StoreError(err)
	}
	return nil
}

// Query normalises and pages the ledger.
func (t *T) Query(ctx context.Context, filter api.Filter) ([]api.Entry, int64, error) {
	normalised, err := internal.NormalizeFilter(filter)
	if err != nil {
		return nil, 0, err
	}
	entries, total, err := t.store.Page(ctx, normalised)
	if err != nil {
		return nil, 0, internal.StoreError(err)
	}
	return entries, total, nil
}

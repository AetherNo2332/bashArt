package audit

import (
	"context"

	"bashart/backend/capability/audit/api"
	"bashart/backend/capability/audit/journal"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/requestmeta"
	"bashart/backend/foundation/tx"
)

// Module is the audit aggregate. It holds one immutable subpackage facade and
// implements api.Recorder.
type Module struct {
	journal *journal.T
}

// New is the only constructor of the audit capability.
func New(deps api.Deps) (*Module, error) {
	if deps.Journal == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "audit.wiring", "api.Deps.Journal is required")
	}
	if deps.NewID == nil || deps.Now == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "audit.wiring", "api.Deps.NewID and api.Deps.Now are required")
	}
	inner, err := journal.New(journal.Deps{
		Store:  deps.Journal,
		Now:    deps.Now,
		NewID:  deps.NewID,
		Redact: deps.Redact,
	})
	if err != nil {
		return nil, err
	}
	return &Module{journal: inner}, nil
}

// Append writes one audited action.
func (m *Module) Append(ctx context.Context, entry api.Entry) error {
	attachRequestMeta(ctx, &entry)
	return m.journal.Append(ctx, entry)
}

// AppendTx writes one audited action through the caller's open transaction.
// The audit row commits or rolls back together with the business write.
func (m *Module) AppendTx(ctx context.Context, txn tx.Tx, entry api.Entry) error {
	attachRequestMeta(ctx, &entry)
	return m.journal.AppendTx(ctx, txn, entry)
}

// attachRequestMeta copies the request/trace id bound to the request context
// onto the entry. This is the single audit write-side choke point: every
// capability that appends through the Recorder gets the inbound correlation
// ids without parsing headers or minting ids itself. A non-empty value the
// caller already supplied wins; a context with no bound metadata leaves both
// fields empty, so an unbound ctx never panics and never generates an id.
func attachRequestMeta(ctx context.Context, entry *api.Entry) {
	requestID, traceID := requestmeta.From(ctx)
	if entry.RequestID == "" {
		entry.RequestID = requestID
	}
	if entry.TraceID == "" {
		entry.TraceID = traceID
	}
}

// Query pages the ledger.
func (m *Module) Query(ctx context.Context, filter api.Filter) ([]api.Entry, int64, error) {
	return m.journal.Query(ctx, filter)
}

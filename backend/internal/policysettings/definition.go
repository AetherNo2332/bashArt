package policysettings

import (
	"context"
	"time"
)

// Definition describes one registered setting. Default must return a fresh
// deep copy on every call; the registry and decoder rely on that to keep
// stored map/slice values from mutating package state.
type Definition[T any] struct {
	Key         string
	Default     func() T
	Normalize   func(*T)
	Validate    func(context.Context, T) error
	AuditAction string
}

// Record is one decoded setting row. Revision 0 means "never configured" for
// a store that has no revision column; reset tombstones keep it monotonic.
type Record[T any] struct {
	Value      T
	Revision   int64
	UpdatedBy  string
	UpdatedAt  time.Time
	Configured bool
}

// AuditFunc receives the before/after JSON payloads inside the same
// transaction as the setting write. Returning an error must roll the write
// back. Callers are responsible for redacting payloads before persisting.
type AuditFunc func(ctx context.Context, before, after []byte) error

// Mutation is one compare-and-swap write.
type Mutation struct {
	ExpectedRevision int64
	ValueJSON        []byte
	ActorID          string
	Audit            AuditFunc
}

// Store persists settings rows. Implementations must provide:
//   - Load returns raw=nil when the key was never configured. The returned
//     revision is the current row/tombstone revision.
//   - CompareAndSwap applies the write only when ExpectedRevision matches the
//     current revision, and runs Audit in the same transaction.
//   - Delete tombstones the row and keeps revision monotonic, running Audit in
//     the same transaction.
type Store interface {
	Load(ctx context.Context, key string) (raw []byte, revision int64, err error)
	CompareAndSwap(ctx context.Context, key string, mutation Mutation) (revision int64, err error)
	Delete(ctx context.Context, key string, expectedRevision int64, actorID string, audit AuditFunc) (revision int64, err error)
}

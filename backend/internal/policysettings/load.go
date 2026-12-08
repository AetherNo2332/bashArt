package policysettings

import (
	"context"
	"encoding/json"
)

// Load reads and decodes one setting. A missing key returns the default with
// Configured=false; a tombstoned key keeps its revision so reset stays
// monotonic.
func Load[T any](ctx context.Context, store Store, def Definition[T]) (Record[T], error) {
	raw, revision, err := store.Load(ctx, def.Key)
	if err != nil {
		return Record[T]{}, wrapStoreError(err)
	}
	value, err := def.Decode(ctx, raw)
	if err != nil {
		return Record[T]{}, err
	}
	return Record[T]{Value: value, Revision: revision, Configured: raw != nil}, nil
}

// Save normalizes, validates and compare-and-swaps one setting. The audit
// callback runs inside the store transaction; an audit error rolls back.
func Save[T any](ctx context.Context, store Store, def Definition[T], value T, expectedRevision int64, actorID string, audit AuditFunc) (Record[T], error) {
	if expectedRevision < 0 {
		return Record[T]{}, &ErrRevisionConflict{Key: def.Key, ExpectedRevision: expectedRevision}
	}
	if def.Normalize != nil {
		def.Normalize(&value)
	}
	if def.Validate != nil {
		if err := def.Validate(ctx, value); err != nil {
			return Record[T]{}, &ErrInvalidSetting{Key: def.Key, Cause: err}
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return Record[T]{}, &ErrInvalidSetting{Key: def.Key, Cause: err}
	}
	revision, err := store.CompareAndSwap(ctx, def.Key, Mutation{
		ExpectedRevision: expectedRevision,
		ValueJSON:        encoded,
		ActorID:          actorID,
		Audit:            audit,
	})
	if err != nil {
		return Record[T]{}, wrapStoreError(err)
	}
	return Record[T]{Value: value, Revision: revision, Configured: true}, nil
}

// Reset tombstones one setting. Revision stays monotonic so a later writer
// cannot resurrect a stale expected revision (ABA).
func Reset[T any](ctx context.Context, store Store, def Definition[T], expectedRevision int64, actorID string, audit AuditFunc) (Record[T], error) {
	if expectedRevision < 0 {
		return Record[T]{}, &ErrRevisionConflict{Key: def.Key, ExpectedRevision: expectedRevision}
	}
	revision, err := store.Delete(ctx, def.Key, expectedRevision, actorID, audit)
	if err != nil {
		return Record[T]{}, wrapStoreError(err)
	}
	return Record[T]{Value: def.Default(), Revision: revision}, nil
}

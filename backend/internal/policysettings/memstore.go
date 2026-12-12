package policysettings

import (
	"context"
	"sync"
)

type memorySetting struct {
	raw       []byte
	revision  int64
	updatedBy string
	tombstone bool
}

// MemoryStore is an in-memory Store for tests and local adapters. It models
// the required CAS/audit/rollback and monotonic-reset semantics so downstream
// packages can verify their contract before the revision column lands.
type MemoryStore struct {
	mu      sync.Mutex
	entries map[string]memorySetting
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{entries: map[string]memorySetting{}}
}

func (s *MemoryStore) Load(_ context.Context, key string) ([]byte, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[key]
	if !ok {
		return nil, 0, nil
	}
	if entry.tombstone {
		return nil, entry.revision, nil
	}
	return append([]byte(nil), entry.raw...), entry.revision, nil
}

func (s *MemoryStore) CompareAndSwap(ctx context.Context, key string, mutation Mutation) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.entries[key]
	if current.revision != mutation.ExpectedRevision {
		return current.revision, &ErrRevisionConflict{Key: key, ExpectedRevision: mutation.ExpectedRevision, CurrentRevision: current.revision}
	}
	var before []byte
	if !current.tombstone {
		before = append([]byte(nil), current.raw...)
	}
	if err := runAudit(ctx, mutation.Audit, before, mutation.ValueJSON); err != nil {
		return current.revision, err
	}
	next := memorySetting{raw: append([]byte(nil), mutation.ValueJSON...), revision: current.revision + 1, updatedBy: mutation.ActorID}
	s.entries[key] = next
	return next.revision, nil
}

func (s *MemoryStore) Delete(ctx context.Context, key string, expectedRevision int64, actorID string, audit AuditFunc) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.entries[key]
	if current.revision != expectedRevision {
		return current.revision, &ErrRevisionConflict{Key: key, ExpectedRevision: expectedRevision, CurrentRevision: current.revision}
	}
	var before []byte
	if !current.tombstone {
		before = append([]byte(nil), current.raw...)
	}
	if err := runAudit(ctx, audit, before, nil); err != nil {
		return current.revision, err
	}
	next := memorySetting{revision: current.revision + 1, updatedBy: actorID, tombstone: true}
	s.entries[key] = next
	return next.revision, nil
}

func runAudit(ctx context.Context, audit AuditFunc, before, after []byte) error {
	if audit == nil {
		return nil
	}
	return audit(ctx, before, after)
}

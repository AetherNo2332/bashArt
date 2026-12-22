package api

import (
	"context"
	"time"

	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Store is the persistence seam implemented by capability/feedback/store and
// injected by assembly/. The domain never imports its own adapter.
type Store interface {
	Create(ctx context.Context, fb Feedback, then func(tx.Tx) error) (Feedback, error)
	Get(ctx context.Context, id string) (Feedback, bool, error)
	ListMine(ctx context.Context, userID string, query ListMineQuery) ([]Feedback, int64, error)
	AdminList(ctx context.Context, query AdminListQuery) ([]Feedback, int64, error)
	Update(ctx context.Context, fb Feedback, expectedRevision int64, then func(tx.Tx) error) (Feedback, error)
	Archive(ctx context.Context, id string, archivedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (Feedback, error)
	Delete(ctx context.Context, id string, then func(tx.Tx) error) error
}

// Clock provides the current time for deterministic timestamps in tests.
type Clock interface {
	Now() time.Time
}

// IDGen mints unique feedback row identifiers (UUIDv7 in production).
type IDGen interface {
	NewID() (string, error)
}

// AdminCheck reports whether actor currently holds administrator authorization.
// Implementations must fail closed.
type AdminCheck interface {
	IsAdmin(ctx context.Context, actor string) (bool, error)
}

// Deps is the complete dependency statement of capability/feedback. There is
// no option bag and no post-construction injection.
type Deps struct {
	Store      Store
	Audit      audit.Sink
	Clock      Clock
	IDGen      IDGen
	AdminCheck AdminCheck
}

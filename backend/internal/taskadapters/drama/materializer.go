package drama

import (
	"context"
	"errors"

	"yingce/backend/internal/task"
)

// ErrMaterializerUnwired is returned by PendingMaterializer until the drama
// result write path is moved behind a validated execution lease.
// Debt: DRAMA-MATERIALIZER-01.
var ErrMaterializerUnwired = errors.New("drama materializer: result write path is not wired")

// PendingMaterializer is the fail-closed drama materializer placeholder. It
// never reports success, so an unwired composition root cannot silently drop a
// result or claim the production was updated.
type PendingMaterializer struct{}

// MaterializeLeased always fails closed; the lease is accepted only to satisfy
// the port contract.
func (PendingMaterializer) MaterializeLeased(_ context.Context, _ task.ExecutionLease) error {
	return ErrMaterializerUnwired
}

var _ Materializer = PendingMaterializer{}

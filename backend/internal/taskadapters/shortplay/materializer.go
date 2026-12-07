package shortplay

import (
	"context"
	"errors"

	"yingce/backend/internal/task"
)

// ErrMaterializerUnwired is returned by PendingMaterializer until the
// composition root switches to LeaseMaterializer with a domain ResultApplier.
// Debt: SHORTPLAY-MATERIALIZER-01.
var ErrMaterializerUnwired = errors.New("shortplay materializer: result write path is not wired")

// PendingMaterializer is the fail-closed shortplay materializer placeholder. It
// never reports success, so an unwired composition root cannot silently drop a
// result or claim the shortplay work was updated.
type PendingMaterializer struct{}

// MaterializeLeased always fails closed; the lease is accepted only to satisfy
// the port contract.
func (PendingMaterializer) MaterializeLeased(_ context.Context, _ task.ExecutionLease) error {
	return ErrMaterializerUnwired
}

var _ Materializer = PendingMaterializer{}

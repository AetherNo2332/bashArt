package shortplay

import (
	"context"
	"errors"

	"yingce/backend/internal/task"
)

// ErrMaterializerUnwired is returned by PendingMaterializer. Production wires
// LeaseMaterializer with the domain ResultApplier; this fail-closed type stays
// for tests and for construction paths that must never report success.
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

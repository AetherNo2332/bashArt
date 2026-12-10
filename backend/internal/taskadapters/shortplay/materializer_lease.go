package shortplay

import (
	"context"
	"errors"
	"strings"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/task"
)

// ErrResultApplierMissing is returned when the lease materializer has no
// shortplay result writer. It is a construction error, never a silent no-op.
var ErrResultApplierMissing = errors.New("shortplay materializer: result applier is required")

// ResultApplier applies a terminal task result inside the shortplay domain.
// Implementations must derive authority only from the validated execution
// lease and must be idempotent by task identity.
type ResultApplier interface {
	ApplyTaskResult(ctx context.Context, lease task.ExecutionLease) error
}

// LeaseMaterializer is the production shortplay materializer: it revalidates
// the lease shape, then delegates to the domain result applier. It never
// fabricates success and never reads owner or target from the result envelope.
type LeaseMaterializer struct {
	applier ResultApplier
}

// NewMaterializer wires a shortplay result applier. A nil applier is a
// construction error so an unwired composition root cannot claim success.
func NewMaterializer(applier ResultApplier) (*LeaseMaterializer, error) {
	if applier == nil {
		return nil, ErrResultApplierMissing
	}
	return &LeaseMaterializer{applier: applier}, nil
}

// MaterializeLeased validates the lease and applies the result.
func (m *LeaseMaterializer) MaterializeLeased(ctx context.Context, lease task.ExecutionLease) error {
	if m == nil || m.applier == nil {
		return ErrMaterializerMissing
	}
	if ctx == nil || ctx.Err() != nil {
		return ErrLeaseInvalid
	}
	if strings.TrimSpace(string(lease.TaskID)) == "" {
		return ErrLeaseInvalid
	}
	if lease.Owner.Kind != identity.OwnerUser || strings.TrimSpace(lease.Owner.ID) == "" {
		return ErrLeaseMismatch
	}
	if lease.Target.Kind != KindShortplay || strings.TrimSpace(lease.Target.ID) == "" {
		return ErrLeaseMismatch
	}
	return m.applier.ApplyTaskResult(ctx, lease)
}

var _ Materializer = (*LeaseMaterializer)(nil)

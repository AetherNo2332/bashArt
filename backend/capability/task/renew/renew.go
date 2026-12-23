// axis: task.renew | root: T

// Package renew runs the fenced lease renewal of capability/task. It is a
// separate invariant from claim and terminal apply: only the original holder
// and epoch, while the task is running and the lease and control grant are
// already live, may extend a lease. The store performs the comparison and the
// write in one transaction; this facade only validates the request shape.
package renew

import (
	"context"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
)

type store interface {
	RenewLease(ctx context.Context, taskID, workerID string, epoch int64, now time.Time, extend time.Duration) (api.Lease, error)
}

// Deps is the renewal facade's complete dependency statement.
type Deps struct {
	Store store
	Now   func() time.Time
}

// T is the lease renewal facade.
type T struct {
	store store
	now   func() time.Time
}

// New validates the renewal dependencies.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.Now == nil {
		return nil, fmt.Errorf("%w: renew Store and Now are required", api.ErrInvalid)
	}
	return &T{store: deps.Store, now: deps.Now}, nil
}

// Renew extends a claimed task's lease for its original holder and epoch. An
// expired or superseded lease answers ErrLeaseLost from the store and can
// never renew itself.
func (t *T) Renew(ctx context.Context, lease api.Lease, extend time.Duration) (api.Lease, error) {
	if strings.TrimSpace(lease.TaskID) == "" || strings.TrimSpace(lease.WorkerID) == "" || lease.Epoch <= 0 {
		return api.Lease{}, fmt.Errorf("%w: a task lease with worker and epoch is required", api.ErrInvalid)
	}
	if extend <= 0 {
		return api.Lease{}, fmt.Errorf("%w: a positive lease extension is required", api.ErrInvalid)
	}
	return t.store.RenewLease(ctx, lease.TaskID, lease.WorkerID, lease.Epoch, t.now().UTC(), extend)
}

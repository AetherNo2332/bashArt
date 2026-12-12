package shortplay

import (
	"context"
	"errors"
)

// ResultApplier applies a validated task result to the shortplay domain. The
// task lease shape stays at the composition root because this domain is
// imported by the repository, so it cannot import the task package itself.
type ResultApplier struct{ Service *Service }

func (a ResultApplier) ApplyTaskResult(ctx context.Context, shortplayID, ownerID, taskID string) error {
	if a.Service == nil {
		return errors.New("shortplay applier: service repository is unavailable")
	}
	if ctx == nil || ctx.Err() != nil {
		return errors.New("shortplay applier: context is not active")
	}
	return a.Service.ApplyTaskResult(ctx, shortplayID, ownerID, taskID)
}

package assembly

import (
	"context"
	"errors"
	"time"
)

type deletionMaintainer interface {
	RetryDeletions(ctx context.Context, owner string, limit int) (int, error)
}

type offloadMaintainer interface {
	DrainOffloads(ctx context.Context, owner string, limit int) (int, error)
}

type logRetainer interface {
	Sweep(ctx context.Context, now time.Time) (deleted int64, skipped bool, err error)
}

// MaintenanceRuntime runs the durable maintenance jobs that are not part of
// task execution: deletion outbox, offload outbox and the 90-day log retention
// sweep. Each job owns its own distributed lease in the capability layer, so
// every process may run this loop while only one performs a given unit of work.
type MaintenanceRuntime struct {
	Deletions deletionMaintainer
	Offloads  offloadMaintainer
	Logs      logRetainer
	Owner     string
	Now       func() time.Time
	Report    func(error)
}

// Run sweeps once immediately and then on each job's cadence: deletion outbox
// 15s, offload outbox 30s, and retention hourly. Errors are reported and retried
// on the next tick; they never turn into a hot loop.
func (r *MaintenanceRuntime) Run(ctx context.Context) {
	if r == nil {
		return
	}
	deletions := time.NewTicker(15 * time.Second)
	offloads := time.NewTicker(30 * time.Second)
	retention := time.NewTicker(time.Hour)
	defer deletions.Stop()
	defer offloads.Stop()
	defer retention.Stop()
	r.report(r.runDeletions(ctx))
	r.report(r.runOffloads(ctx))
	r.report(r.runRetention(ctx))
	for {
		select {
		case <-ctx.Done():
			return
		case <-deletions.C:
			r.report(r.runDeletions(ctx))
		case <-offloads.C:
			r.report(r.runOffloads(ctx))
		case <-retention.C:
			r.report(r.runRetention(ctx))
		}
	}
}

// RunOnce attempts each maintenance slice once. Independent jobs still run
// when an earlier job fails.
func (r *MaintenanceRuntime) RunOnce(ctx context.Context) error {
	if r == nil || ctx.Err() != nil {
		return nil
	}
	var errs []error
	if err := r.runDeletions(ctx); err != nil {
		errs = append(errs, err)
	}
	if err := r.runOffloads(ctx); err != nil {
		errs = append(errs, err)
	}
	if err := r.runRetention(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (r *MaintenanceRuntime) report(err error) {
	if err != nil && r.Report != nil {
		r.Report(err)
	}
}

func (r *MaintenanceRuntime) runDeletions(ctx context.Context) error {
	if r.Deletions != nil {
		if _, err := r.Deletions.RetryDeletions(ctx, r.Owner, 0); err != nil {
			return err
		}
	}
	return nil
}

func (r *MaintenanceRuntime) runOffloads(ctx context.Context) error {
	if r.Offloads != nil {
		if _, err := r.Offloads.DrainOffloads(ctx, r.Owner, 0); err != nil {
			return err
		}
	}
	return nil
}

func (r *MaintenanceRuntime) runRetention(ctx context.Context) error {
	if r.Logs != nil {
		now := time.Now
		if r.Now != nil {
			now = r.Now
		}
		if _, _, err := r.Logs.Sweep(ctx, now()); err != nil {
			return err
		}
	}
	return nil
}

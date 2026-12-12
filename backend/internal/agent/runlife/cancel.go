package runlife

import "context"

type StopView struct {
	ID, Status     string
	CleanupPending bool
}
type Cancellation[T any] struct {
	Load          func() (T, error)
	PauseMessages func(T) (T, error)
	View          func(T) StopView
	Persist       func(T) error
	Detach        func(string) error
	LogDetach     func(string, error)
	Refresh       func(string) (T, error)
	Cleanup       func(context.Context, T) error
	Conflict      func(error) bool
}

// Cancel pauses queued messages before checking terminal status. A cleanup CAS
// conflict succeeds only after rereading a durable cancelled execution.
func Cancel[T any](ctx context.Context, port Cancellation[T]) error {
	if !port.ready() {
		return ErrUnavailable
	}
	run, err := port.Load()
	if err != nil {
		return err
	}
	run, err = port.PauseMessages(run)
	if err != nil {
		return err
	}
	view := port.View(run)
	if view.Status == "completed" || ((view.Status == "failed" || view.Status == "cancelled") && !view.CleanupPending) {
		return nil
	}
	if view.Status != "failed" && view.Status != "cancelled" {
		if err := port.Persist(run); err != nil {
			return err
		}
	}
	if err := port.Detach(view.ID); err != nil {
		port.LogDetach(view.ID, err)
	}
	latest, err := port.Refresh(view.ID)
	if err != nil {
		return err
	}
	if err := port.Cleanup(ctx, latest); err != nil {
		if port.Conflict(err) {
			current, readErr := port.Refresh(view.ID)
			if readErr == nil && port.View(current).Status == "cancelled" {
				return nil
			}
		}
		return err
	}
	return nil
}
func (p Cancellation[T]) ready() bool {
	return p.Load != nil && p.PauseMessages != nil && p.View != nil && p.Persist != nil && p.Detach != nil && p.LogDetach != nil && p.Refresh != nil && p.Cleanup != nil && p.Conflict != nil
}

// PersistCancellation preserves the original conflict cause unless a current
// durable read proves that another caller committed the same cancellation.
func PersistCancellation[T any](write func() error, read func() (T, error), cancelled func(T) bool, conflict func(error) bool) error {
	if write == nil || read == nil || cancelled == nil || conflict == nil {
		return ErrUnavailable
	}
	err := write()
	if err == nil || !conflict(err) {
		return err
	}
	current, readErr := read()
	if readErr != nil {
		return readErr
	}
	if !cancelled(current) {
		return err
	}
	return nil
}

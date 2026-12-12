package runlife

import (
	"context"
	"yingce/backend/internal/agent/runtime"
)

// CleanupView is an operation-local projection. Corrupt checkpoints use durable
// row indexes; a valid checkpoint may distinguish detached async work.
type CleanupView struct {
	Pending                                 bool
	Status                                  string
	Decoded, Interrupted, Batch, LegacyCall bool
	ActiveID, MediaID, ScopeID              string
}
type Cleanup[T any] struct {
	Idle                func(T, string)
	FinalizeInterrupted func(T) error
	CheckpointFailure   func(error) bool
	Refresh             func(T) (T, error)
	CancelTasks         func(context.Context, T, string, string) (map[string]bool, error)
	BatchCleanup        func(context.Context, T, map[string]bool) (bool, error)
	LegacyCleanup       func(T) error
	// Commit owns one transaction containing terminal materialization, clearing
	// CleanupPending, refunding the holding reservation and releasing leases.
	Commit func(T, string, string) error
}

func FinishCleanup[T any](ctx context.Context, run T, view CleanupView, port Cleanup[T]) error {
	if !view.Pending || !runtime.TerminalStatus(view.Status) {
		return nil
	}
	if !port.ready() {
		return ErrUnavailable
	}
	port.Idle(run, view.ScopeID)
	var err error
	run, err = port.finalize(run, view)
	if err != nil {
		return err
	}
	seen, err := port.CancelTasks(ctx, run, view.ActiveID, view.MediaID)
	if err != nil {
		return err
	}
	if view.Decoded && view.Batch {
		waiting, err := port.BatchCleanup(ctx, run, seen)
		if err != nil {
			return err
		}
		if waiting {
			return nil
		}
	}
	mediaID := view.MediaID
	if mediaID != "" && view.Decoded && view.LegacyCall {
		err := port.LegacyCleanup(run)
		if err != nil && !port.CheckpointFailure(err) {
			return err
		}
		if err == nil {
			current, err := port.Refresh(run)
			if err != nil {
				return err
			}
			run, mediaID = current, ""
		}
	}
	return port.Commit(run, mediaID, view.ScopeID)
}
func (p Cleanup[T]) ready() bool {
	return p.Idle != nil && p.FinalizeInterrupted != nil && p.CheckpointFailure != nil && p.Refresh != nil && p.CancelTasks != nil && p.BatchCleanup != nil && p.LegacyCleanup != nil && p.Commit != nil
}

func (p Cleanup[T]) finalize(run T, view CleanupView) (T, error) {
	if !view.Decoded || !view.Interrupted {
		return run, nil
	}
	if err := p.FinalizeInterrupted(run); err != nil && !p.CheckpointFailure(err) {
		return run, err
	}
	return p.Refresh(run)
}

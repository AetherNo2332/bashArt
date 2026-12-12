package sessioncontrol

import (
	"encoding/json"

	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/model"
)

// RunCodec binds the caller's single checkpoint codec to the control-run
// projection. Decode errors keep their owner; no decoded state is cached
// across the snapshot, authorization and commit boundaries.
type RunCodec[T any] struct {
	Decode            func(*model.CloudAgentExecution) (T, error)
	PermissionAllowed func(*T, string) bool
	Authorize         func(*model.CloudAgentExecution, *T) error
	ApplyChanges      func(*T, []checkpointpatch.Change) error
	Event             func(*model.CloudAgentExecution, *T, string, json.RawMessage) error
	Save              func(*model.CloudAgentExecution, *T) error
}

func (c RunCodec[T]) ready() error {
	if c.Decode == nil || c.PermissionAllowed == nil || c.Authorize == nil || c.ApplyChanges == nil || c.Event == nil || c.Save == nil {
		return ErrUnavailable
	}
	return nil
}

// SnapshotRun restores the canonical checkpoint for policy evaluation without
// mutating the row.
func SnapshotRun[T any](run *model.CloudAgentExecution, _ string, codec RunCodec[T]) (Run, error) {
	if run == nil {
		return Run{}, ErrUnavailable
	}
	if err := codec.ready(); err != nil {
		return Run{}, err
	}
	state, err := codec.Decode(run)
	if err != nil {
		return Run{}, err
	}
	raw, err := json.Marshal(&state)
	if err != nil {
		return Run{}, err
	}
	return Run{
		Status:                run.Status,
		Checkpoint:            raw,
		PermissionAllowed:     codec.PermissionAllowed(&state, "request_approval"),
		AutoPermissionAllowed: codec.PermissionAllowed(&state, "auto"),
	}, nil
}

// AuthorizeRun precedes any permission mutation, including retries.
func AuthorizeRun[T any](run *model.CloudAgentExecution, codec RunCodec[T]) error {
	if run == nil {
		return ErrUnavailable
	}
	if codec.Decode == nil || codec.Authorize == nil {
		return ErrUnavailable
	}
	state, err := codec.Decode(run)
	if err != nil {
		return err
	}
	return codec.Authorize(run, &state)
}

// ApplyDecision commits the owner decision as field patches followed by events
// and one save, preserving the existing control transaction ordering.
func ApplyDecision[T any](run *model.CloudAgentExecution, decision Decision, codec RunCodec[T]) error {
	if run == nil {
		return ErrUnavailable
	}
	if codec.Decode == nil || codec.ApplyChanges == nil || codec.Event == nil || codec.Save == nil {
		return ErrUnavailable
	}
	state, err := codec.Decode(run)
	if err != nil {
		return err
	}
	if err := codec.ApplyChanges(&state, decision.Changes); err != nil {
		return err
	}
	for _, event := range decision.Events {
		if err := codec.Event(run, &state, event.Kind, event.Payload); err != nil {
			return err
		}
	}
	return codec.Save(run, &state)
}

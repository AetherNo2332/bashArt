package runops

import (
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
)

// ApplyFacadeEffect is the single ordering rule for command sessions: compare
// the checkpoint the session was opened from against the checkpoint after
// execution, stage the compared changes first, then emit validated events in
// their recorded order. A prepare or apply failure publishes nothing. Events
// are never rolled back after staging succeeds, so the caller must own the
// transaction and the publish boundary.
func ApplyFacadeEffect(before, current json.RawMessage, owned *FacadeState, apply func([]checkpointpatch.Change) error, emit func(FacadeEvent) error) error {
	if owned == nil || apply == nil || emit == nil {
		return ErrUnavailable
	}
	effect, err := PrepareFacadeEffect(before, current, owned)
	if err != nil {
		return err
	}
	if err = apply(effect.Changes); err != nil {
		return err
	}
	for _, event := range effect.Events {
		if err = emit(event); err != nil {
			return err
		}
	}
	return nil
}

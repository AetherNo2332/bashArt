package runops

import (
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// DirectorCommitPort is bound to the caller's original run transaction. Shared
// checkpoint encoding stays with the agent; transition and receipt order live here.
type DirectorCommitPort interface {
	ApplyDirectorChanges([]checkpointpatch.Change) error
	SetDirectorWait(phase, kind, id, reason string)
	DirectorEvent(DirectorEvent) error
	DirectorToolResult(canvasruntime.Call, json.RawMessage, error) error
	SaveDirector() error
}

func ApplyDirectorCommit(port DirectorCommitPort, commit DirectorCommit) error {
	if missing(port) {
		return ErrUnavailable
	}
	t := commit.Transition
	if len(t.Changes) > 0 {
		if err := port.ApplyDirectorChanges(t.Changes); err != nil {
			return err
		}
		port.SetDirectorWait(t.Phase, t.WaitKind, t.WaitID, t.WaitReason)
		for _, event := range t.Events {
			if err := port.DirectorEvent(event); err != nil {
				return err
			}
		}
	}
	if commit.Call != nil {
		if len(t.Result) > 0 && !json.Valid(t.Result) {
			return ErrUnavailable
		}
		if err := port.DirectorToolResult(*commit.Call, t.Result, commit.ToolError); err != nil {
			return err
		}
	}
	return port.SaveDirector()
}

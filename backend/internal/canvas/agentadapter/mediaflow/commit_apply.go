package mediaflow

import (
	"encoding/json"

	"yingce/backend/internal/agent/checkpointpatch"
)

// CommitPorts is the caller's single checkpoint codec. The owner keeps patch,
// receipt, event, generation-notice and run-state ordering; the ports only
// project each typed step into the caller's state shape.
type CommitPorts struct {
	ApplyChanges         func([]checkpointpatch.Change) error
	Receipt              func(Call, json.RawMessage, error) error
	Event                func(string, json.RawMessage) error
	GenerationOutcomes   func([]GenerationOutcome) error
	InvalidateCanvasRead func()
	ApplyRun             func(Commit)
	Save                 func() error
}

func (p CommitPorts) ready() bool {
	return p.ApplyChanges != nil && p.Receipt != nil && p.Event != nil && p.GenerationOutcomes != nil && p.InvalidateCanvasRead != nil && p.ApplyRun != nil && p.Save != nil
}

// ApplyCommit applies one media commit in the existing order. A malformed
// receipt, event or generation outcome aborts before the run row is saved.
func ApplyCommit(commit Commit, ports CommitPorts) error {
	if !ports.ready() {
		return ErrUnavailable
	}
	if err := ports.ApplyChanges(commit.Changes); err != nil {
		return err
	}
	for _, receipt := range commit.Receipts {
		if err := ports.Receipt(receipt.Call, receipt.Result, receipt.Cause); err != nil {
			return err
		}
	}
	for _, event := range commit.Events {
		if err := ports.Event(event.Kind, event.Payload); err != nil {
			return err
		}
	}
	if len(commit.GenerationOutcomes) > 0 {
		var outcomes []GenerationOutcome
		if err := json.Unmarshal(commit.GenerationOutcomes, &outcomes); err != nil {
			return err
		}
		if err := ports.GenerationOutcomes(outcomes); err != nil {
			return err
		}
	}
	if commit.InvalidateCanvasRead {
		ports.InvalidateCanvasRead()
	}
	ports.ApplyRun(commit)
	return ports.Save()
}

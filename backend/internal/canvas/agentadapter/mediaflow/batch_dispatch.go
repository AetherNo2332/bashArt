package mediaflow

import (
	"encoding/json"
	"reflect"

	"yingce/backend/internal/agent/checkpointpatch"
)

// DispatchFacts is a narrow proposal, not authority to replace a checkpoint.
// Raw calls retain worker fields unknown to the media projection.
type DispatchFacts struct {
	Calls             json.RawMessage `json:"calls"`
	CallIndex         int             `json:"callIndex"`
	PiToolBatchTaskID string          `json:"piToolBatchTaskId,omitempty"`
}

// DispatchFromCheckpoint never manufactures a call missing from the proposal.
func DispatchFromCheckpoint(proposed json.RawMessage) (DispatchFacts, error) {
	var facts DispatchFacts
	err := json.Unmarshal(proposed, &facts)
	return facts, err
}

func dispatchChanges(baseline json.RawMessage, facts DispatchFacts, call Call) ([]checkpointpatch.Change, error) {
	if err := validateDispatchCall(facts, call); err != nil {
		return nil, err
	}
	return comparedDispatchChanges(baseline, facts)
}

func validateDispatchCall(facts DispatchFacts, call Call) error {
	var calls []Call
	if err := json.Unmarshal(facts.Calls, &calls); err != nil {
		return ErrConflict
	}
	if call.ID == "" || call.Function.Name != "media_batch_control" || facts.CallIndex < 0 || facts.CallIndex >= len(calls) {
		return ErrConflict
	}
	actual := calls[facts.CallIndex]
	actual.MutationID, call.MutationID = "", ""
	if !reflect.DeepEqual(actual, call) {
		return ErrConflict
	}
	seen := make(map[string]bool, len(calls))
	for _, candidate := range calls {
		if candidate.ID == "" || seen[candidate.ID] {
			return ErrConflict
		}
		seen[candidate.ID] = true
	}
	return nil
}

func comparedDispatchChanges(baseline json.RawMessage, facts DispatchFacts) ([]checkpointpatch.Change, error) {
	var before map[string]json.RawMessage
	if err := json.Unmarshal(baseline, &before); err != nil || before == nil {
		return nil, ErrConflict
	}
	if err := validateDispatchPrefix(baseline, facts); err != nil {
		return nil, err
	}
	rawCalls, err := preserveDispatchExtensions(before["calls"], facts.Calls)
	if err != nil {
		return nil, err
	}
	index, _ := json.Marshal(facts.CallIndex)
	taskID, _ := json.Marshal(facts.PiToolBatchTaskID)
	return []checkpointpatch.Change{
		{Path: []string{"calls"}, Before: before["calls"], After: rawCalls},
		{Path: []string{"callIndex"}, Before: before["callIndex"], After: index},
		{Path: []string{"piToolBatchTaskId"}, Before: before["piToolBatchTaskId"], After: taskID},
	}, nil
}

func validateDispatchPrefix(baseline json.RawMessage, facts DispatchFacts) error {
	var previous DispatchFacts
	if err := json.Unmarshal(baseline, &previous); err != nil {
		return ErrConflict
	}
	var old, next []Call
	if previous.Calls != nil {
		if err := json.Unmarshal(previous.Calls, &old); err != nil {
			return ErrConflict
		}
	}
	if err := json.Unmarshal(facts.Calls, &next); err != nil || len(next) < len(old) {
		return ErrConflict
	}
	for index, call := range old {
		// Arguments remain exact strings, including JSON whitespace and key order.
		if !reflect.DeepEqual(call, next[index]) {
			return ErrConflict
		}
	}
	if facts.CallIndex < len(old) {
		if len(next) != len(old) || facts.CallIndex != previous.CallIndex || facts.PiToolBatchTaskID != previous.PiToolBatchTaskID {
			return ErrConflict
		}
	}
	return nil
}

func preserveDispatchExtensions(baseline, proposal json.RawMessage) (json.RawMessage, error) {
	var previous, proposed []json.RawMessage
	if baseline != nil {
		if err := json.Unmarshal(baseline, &previous); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(proposal, &proposed); err != nil {
		return nil, err
	}
	if len(proposed) < len(previous) {
		return nil, ErrConflict
	}
	for index, old := range previous {
		// The persisted prefix wins, including every unknown nested field.
		proposed[index] = old
	}
	return json.Marshal(proposed)
}

// ControlBatchWithDispatch attaches the proposal and changes batch ownership in
// the existing user/run/revision transaction. Callers must pass the persisted Run.
func (r *Runtime) ControlBatchWithDispatch(run Run, call Call, facts DispatchFacts) error {
	return r.controlBatch(run, call, &facts)
}

// ControlBatchFromState reads dispatch facts from the caller's in-memory state
// proposal. It does not synthesize calls that the proposal never contained.
func (r *Runtime) ControlBatchFromState(run Run, call Call, state json.RawMessage) error {
	facts, err := DispatchFromCheckpoint(state)
	if err != nil {
		return err
	}
	return r.ControlBatchWithDispatch(run, call, facts)
}

func batchControlState(run Run, call Call, facts *DispatchFacts) (*mediaState, error) {
	if facts == nil {
		current, err := DispatchFromCheckpoint(run.Checkpoint)
		if err != nil {
			return nil, err
		}
		facts = &current
	}
	changes, err := dispatchChanges(run.Checkpoint, *facts, call)
	if err != nil {
		return nil, err
	}
	proposed, err := checkpointpatch.Apply(run.Checkpoint, changes)
	if err != nil {
		return nil, err
	}
	s, err := decodeState(proposed)
	if err != nil {
		return nil, err
	}
	s.dispatchChanges = changes
	return s, nil
}

func (r *Runtime) mutateBatchControl(run Run, s *mediaState, mutate func(Transaction) error) error {
	return r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
		current := tx.Current()
		if current.Identity != run.Identity || run.UserID == "" || run.RunID == "" {
			return ErrConflict
		}
		if _, err := checkpointpatch.Apply(current.Checkpoint, s.dispatchChanges); err != nil {
			return err
		}
		var baseline map[string]json.RawMessage
		if err := json.Unmarshal(run.Checkpoint, &baseline); err != nil {
			return err
		}
		guard := checkpointpatch.Change{Path: []string{"mediaBatch"}, Before: baseline["mediaBatch"], After: baseline["mediaBatch"]}
		if _, err := checkpointpatch.Apply(current.Checkpoint, []checkpointpatch.Change{guard}); err != nil {
			return err
		}
		return mutate(tx)
	})
}

func (r *Runtime) replayBatchControl(run Run, s *mediaState, call Call) error {
	facts, err := DispatchFromCheckpoint(run.Checkpoint)
	if err != nil {
		return err
	}
	if _, err := dispatchChanges(run.Checkpoint, facts, call); err != nil {
		return err
	}
	if err := r.mutateBatchControl(run, s, func(tx Transaction) error { return nil }); err != nil {
		return err
	}
	if s.MediaBatch.active() {
		return r.StartBatchRunner(run.UserID, run.RunID)
	}
	return nil
}

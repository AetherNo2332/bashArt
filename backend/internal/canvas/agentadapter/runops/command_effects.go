package runops

import (
	"bytes"
	"encoding/json"
	"yingce/backend/internal/agent/checkpointpatch"
)

// FacadeChanges compares only command-owned fields. The canonical self-compare
// is a guard: any intervening canonical change requires fresh command planning.
func FacadeChanges(before json.RawMessage, state *FacadeState) ([]checkpointpatch.Change, error) {
	if state == nil {
		return nil, ErrUnavailable
	}
	var old, next map[string]json.RawMessage
	if err := json.Unmarshal(before, &old); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &next); err != nil {
		return nil, err
	}
	changes := []checkpointpatch.Change{{Path: []string{"canonical"}, Before: old["canonical"], After: old["canonical"]}}
	for _, key := range []string{"canvasRead", "serverSnapshotHashes", "mediaBatch"} {
		if !bytes.Equal(old[key], next[key]) {
			changes = append(changes, checkpointpatch.Change{Path: []string{key}, Before: old[key], After: next[key]})
		}
	}
	return changes, nil
}

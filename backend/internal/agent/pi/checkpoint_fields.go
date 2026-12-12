package pi

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/agent/checkpointpatch"
	agentruntime "yingce/backend/internal/agent/runtime"
)

// checkpointFields only decodes the fields owned by one operation. Unknown
// fields stay raw, including integers outside the float64 exact range.
func checkpointFields(checkpoint agentruntime.Checkpoint) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint.Raw, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, fmt.Errorf("Pi checkpoint must be an object")
	}
	return fields, nil
}

type checkpointValue struct {
	path  []string
	value any
}

func patchCheckpoint(checkpoint agentruntime.Checkpoint, values ...checkpointValue) (agentruntime.Checkpoint, error) {
	fields, err := checkpointFields(checkpoint)
	if err != nil {
		return agentruntime.Checkpoint{}, err
	}
	changes := make([]checkpointpatch.Change, 0, len(values))
	for _, item := range values {
		before := fields[item.path[0]]
		for _, key := range item.path[1:] {
			var parent map[string]json.RawMessage
			if err := json.Unmarshal(before, &parent); err != nil {
				return agentruntime.Checkpoint{}, err
			}
			before = parent[key]
		}
		after, err := json.Marshal(item.value)
		if err != nil {
			return agentruntime.Checkpoint{}, err
		}
		changes = append(changes, checkpointpatch.Change{Path: item.path, Before: before, After: after})
	}
	checkpoint.Raw, err = checkpointpatch.Apply(checkpoint.Raw, changes)
	return checkpoint, err
}

func fieldValue(name string, value any) checkpointValue {
	return checkpointValue{path: []string{name}, value: value}
}

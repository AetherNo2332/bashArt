// Package checkpointpatch applies field-scoped changes to opaque checkpoints.
// Unrelated values are never decoded into floating point or partial DTOs.
package checkpointpatch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

var ErrConflict = errors.New("checkpoint field changed")

// Change compares a field against the value originally read, then replaces it.
// A nil Before denotes an absent field; JSON null is an explicit value.
// A nil After deletes a field. Parent objects must already exist.
type Change struct {
	Path   []string
	Before json.RawMessage
	After  json.RawMessage
}

// Apply stages all changes and publishes no output if a comparison fails.
// Callers still commit the resulting checkpoint under their existing row CAS.
func Apply(current json.RawMessage, changes []Change) (json.RawMessage, error) {
	staged := bytes.Clone(current)
	for _, change := range changes {
		if len(change.Path) == 0 {
			return nil, errors.New("checkpoint patch requires a field path")
		}
		if change.After != nil && !json.Valid(change.After) {
			return nil, errors.New("checkpoint patch contains invalid JSON")
		}
		var err error
		staged, err = applyField(staged, change.Path, change.Before, change.After)
		if err != nil {
			return nil, err
		}
	}
	return staged, nil
}

func applyField(raw json.RawMessage, path []string, before, after json.RawMessage) (json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, errors.New("checkpoint patch parent must be an object")
	}
	key := path[0]
	value, present := object[key]
	if len(path) > 1 {
		if !present {
			return nil, fmt.Errorf("checkpoint patch parent %q is absent", key)
		}
		updated, err := applyField(value, path[1:], before, after)
		if err != nil {
			return nil, err
		}
		object[key] = updated
	} else {
		if present != (before != nil) || !equalJSON(value, before) {
			return nil, fmt.Errorf("%w: %s", ErrConflict, key)
		}
		if after == nil {
			delete(object, key)
		} else {
			object[key] = bytes.Clone(after)
		}
	}
	return json.Marshal(object)
}

func equalJSON(a, b json.RawMessage) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	var left, right bytes.Buffer
	if json.Compact(&left, a) != nil || json.Compact(&right, b) != nil {
		return false
	}
	return bytes.Equal(left.Bytes(), right.Bytes())
}

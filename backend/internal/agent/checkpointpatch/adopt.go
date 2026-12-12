package checkpointpatch

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	agentruntime "yingce/backend/internal/agent/runtime"
)

// StateCheckpoint serializes a complete runtime state into an opaque envelope.
// Adoption must still name only the fields one operation owns; unrelated state
// is never decoded back through the full object.
func StateCheckpoint(value any) (agentruntime.Checkpoint, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return agentruntime.Checkpoint{}, err
	}
	return agentruntime.Checkpoint{Raw: raw}, nil
}

// Field decodes one operation-owned checkpoint path. All fields are decoded
// before any target is written, so a later failure cannot leave a partial
// adoption behind.
type Field struct {
	path   string
	decode func(json.RawMessage) (func(), error)
}

// Target binds a checkpoint path to the Go value this operation owns. The
// target keeps its concrete type; sibling and unknown fields are not decoded.
func Target[T any](path string, target *T) Field {
	return Field{path: path, decode: func(raw json.RawMessage) (func(), error) {
		if target == nil {
			return nil, errors.New("checkpoint adoption target is nil")
		}
		var value T
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		return func() { *target = value }, nil
	}}
}

// AdoptFields decodes every field first, then applies all commits in order.
// Nested parents must already be objects; an absent or invalid field fails the
// whole adoption and no target is modified.
func AdoptFields(checkpoint agentruntime.Checkpoint, fields ...Field) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint.Raw, &root); err != nil {
		return err
	}
	if root == nil {
		return errors.New("checkpoint adoption root must be an object")
	}
	apply := make([]func(), 0, len(fields))
	for _, field := range fields {
		if field.path == "" || field.decode == nil {
			return errors.New("checkpoint adoption requires a field path and decoder")
		}
		object := root
		parts := strings.Split(field.path, ".")
		for _, part := range parts[:len(parts)-1] {
			var nested map[string]json.RawMessage
			if err := json.Unmarshal(object[part], &nested); err != nil {
				return err
			}
			if nested == nil {
				return fmt.Errorf("checkpoint adoption parent %q is not an object", part)
			}
			object = nested
		}
		commit, err := field.decode(object[parts[len(parts)-1]])
		if err != nil {
			return err
		}
		if commit == nil {
			return errors.New("checkpoint adoption field has no commit")
		}
		apply = append(apply, commit)
	}
	for _, commit := range apply {
		commit()
	}
	return nil
}

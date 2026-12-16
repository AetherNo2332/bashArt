package internal

import (
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/capability/generation/api"
)

// Deps is the empty dependency statement.
type Deps struct{}

// T is the stateless reference parser.
type T struct{}

// New builds the parser.
func New(deps Deps) (*T, error) { return &T{}, nil }

// ParseTaskReferences parses either grouped task input or a plain array.
func (t *T) ParseTaskReferences(raw json.RawMessage) ([]api.ReferenceInput, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var array []json.RawMessage
	if err := json.Unmarshal(raw, &array); err == nil {
		out := make([]api.ReferenceInput, 0, len(array))
		for _, item := range array {
			ref, err := t.parseEntry(item, "", false)
			if err != nil {
				return nil, err
			}
			out = append(out, ref)
		}
		return out, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, fmt.Errorf("%w: expected a reference array or task input object", api.ErrInvalidReferences)
	}
	type group struct {
		key, kind string
		mask      bool
	}
	groups := []group{
		{"referenceImages", "image", false}, {"referenceVideos", "video", false},
		{"referenceAudios", "audio", false}, {"mask", "image", true},
	}
	var out []api.ReferenceInput
	for _, g := range groups {
		value, ok := object[g.key]
		if !ok || strings.TrimSpace(string(value)) == "null" {
			continue
		}
		if g.mask {
			ref, err := t.parseEntry(value, "image", true)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(ref.Role) == "" {
				ref.Role = "mask"
			}
			out = append(out, ref)
			continue
		}
		var items []json.RawMessage
		if err := json.Unmarshal(value, &items); err != nil {
			return nil, fmt.Errorf("%w: %s must be an array", api.ErrInvalidReferences, g.key)
		}
		for _, item := range items {
			ref, err := t.parseEntry(item, g.kind, false)
			if err != nil {
				return nil, err
			}
			out = append(out, ref)
		}
	}
	for _, key := range []string{"references", "inputs"} {
		value, ok := object[key]
		if !ok || strings.TrimSpace(string(value)) == "null" {
			continue
		}
		var items []json.RawMessage
		if err := json.Unmarshal(value, &items); err != nil {
			return nil, fmt.Errorf("%w: %s must be an array", api.ErrInvalidReferences, key)
		}
		for _, item := range items {
			ref, err := t.parseEntry(item, "", false)
			if err != nil {
				return nil, err
			}
			out = append(out, ref)
		}
	}
	return out, nil
}

func (t *T) parseEntry(raw json.RawMessage, kindHint string, mask bool) (api.ReferenceInput, error) {
	var entry map[string]any
	if err := json.Unmarshal(raw, &entry); err != nil || entry == nil {
		return api.ReferenceInput{}, fmt.Errorf("%w: every reference must be an object", api.ErrInvalidReferences)
	}
	kind := strings.ToLower(strings.TrimSpace(firstText(entry, "kind", "type")))
	if kind == "" {
		role := strings.ToLower(strings.TrimSpace(firstText(entry, "role")))
		switch role {
		case "first_frame", "first-frame", "last_frame", "last-frame", "reference", "mask":
			kind = "image"
		}
	}
	if kind == "" {
		kind = kindHint
	}
	if mask {
		kind = "image"
	}
	switch kind {
	case "image", "video", "audio":
	default:
		return api.ReferenceInput{}, fmt.Errorf("%w: unsupported reference kind %q", api.ErrInvalidReferences, kind)
	}
	id := firstText(entry, "id", "resourceId", "resource_id", "resourceID")
	if id == "" {
		storageKey := firstText(entry, "storageKey", "storage_key")
		if strings.HasPrefix(storageKey, "resource:") {
			id = strings.TrimPrefix(storageKey, "resource:")
		}
	}
	if id == "" {
		id = firstText(entry, "url")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return api.ReferenceInput{}, fmt.Errorf("%w: reference id is required", api.ErrInvalidReferences)
	}
	role := t.NormalizeReferenceRole(firstText(entry, "role"))
	if mask {
		role = "mask"
	}
	return api.ReferenceInput{Kind: kind, Role: role, ID: id}, nil
}

func firstText(entry map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := entry[key]; ok {
			if text, ok := value.(string); ok {
				if trimmed := strings.TrimSpace(text); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

// NormalizeReferenceRole folds common frame spellings without discarding an
// unknown custom role.
func (t *T) NormalizeReferenceRole(role string) string {
	trimmed := strings.TrimSpace(role)
	switch strings.ToLower(trimmed) {
	case "first-frame", "first_frame":
		return "first_frame"
	case "last-frame", "last_frame":
		return "last_frame"
	default:
		return trimmed
	}
}

// ReferenceGroupKey returns the grouping bucket for the reference kind.
func (t *T) ReferenceGroupKey(ref api.ReferenceInput) string {
	switch strings.ToLower(strings.TrimSpace(ref.Kind)) {
	case "image":
		return "referenceImages"
	case "video":
		return "referenceVideos"
	case "audio":
		return "referenceAudios"
	default:
		return ""
	}
}

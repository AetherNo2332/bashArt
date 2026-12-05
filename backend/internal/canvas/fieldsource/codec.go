// Package fieldsource converts between canonical canvas documents and S1
// structured entity/field rows without mutating repository or command layers.
package fieldsource

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

const (
	NodeEntityPrefix         = "node:"
	ConnectionEntityPrefix   = "connection:"
	ProjectEntityPrefix      = "project:"
	NodeOrderEntityKey       = "project:nodeOrder"
	ConnectionOrderEntityKey = "project:connectionOrder"
)

// EncodePathSegment encodes one object key as a reversible dot-path segment.
// Plain keys (no '.', '~', or empty string) remain verbatim such as "metadata.content".
func EncodePathSegment(segment string) string {
	if segment == "" {
		return "~2"
	}
	if !strings.ContainsAny(segment, "~.") {
		return segment
	}
	escaped := strings.ReplaceAll(segment, "~", "~0")
	return strings.ReplaceAll(escaped, ".", "~1")
}

// DecodePath splits an encoded dot-path back into its exact object key segments.
func DecodePath(encoded string) ([]string, error) {
	if encoded == "" {
		return nil, nil
	}
	rawParts := strings.Split(encoded, ".")
	parts := make([]string, len(rawParts))
	for i, token := range rawParts {
		if token == "~2" {
			parts[i] = ""
			continue
		}
		decoded, err := unescapeSegment(token)
		if err != nil {
			return nil, err
		}
		parts[i] = decoded
	}
	return parts, nil
}

func unescapeSegment(token string) (string, error) {
	if !strings.ContainsRune(token, '~') {
		return token, nil
	}
	var out strings.Builder
	out.Grow(len(token))
	for i := 0; i < len(token); i++ {
		if token[i] != '~' {
			out.WriteByte(token[i])
			continue
		}
		if i+1 >= len(token) {
			return "", fmt.Errorf("invalid field path escape in %q", token)
		}
		switch token[i+1] {
		case '0':
			out.WriteByte('~')
		case '1':
			out.WriteByte('.')
		default:
			return "", fmt.Errorf("unknown field path escape ~%c in %q", token[i+1], token)
		}
		i++
	}
	return out.String(), nil
}

// FlattenMap converts an entity object map into sorted leaf CanvasField rows.
func FlattenMap(canvasID, epoch, entityKey string, obj map[string]any, commitRevision int64, operationID string) ([]model.CanvasField, error) {
	if len(obj) == 0 {
		return []model.CanvasField{newFieldRow(canvasID, epoch, entityKey, "", "{}", commitRevision, operationID)}, nil
	}
	var out []model.CanvasField
	if err := appendFlattenedMap(canvasID, epoch, entityKey, "", obj, commitRevision, operationID, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// FlattenValue converts any top-level project field value into leaf CanvasField rows.
func FlattenValue(canvasID, epoch, entityKey string, value any, commitRevision int64, operationID string) ([]model.CanvasField, error) {
	if obj, ok := value.(map[string]any); ok {
		return FlattenMap(canvasID, epoch, entityKey, obj, commitRevision, operationID)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return []model.CanvasField{newFieldRow(canvasID, epoch, entityKey, "", string(encoded), commitRevision, operationID)}, nil
}

func appendFlattenedMap(canvasID, epoch, entityKey, prefix string, obj map[string]any, commitRevision int64, operationID string, out *[]model.CanvasField) error {
	keys := sortedKeys(obj)
	for _, key := range keys {
		seg := EncodePathSegment(key)
		path := seg
		if prefix != "" {
			path = prefix + "." + seg
		}
		val := obj[key]
		if nested, ok := val.(map[string]any); ok && len(nested) > 0 {
			if err := appendFlattenedMap(canvasID, epoch, entityKey, path, nested, commitRevision, operationID, out); err != nil {
				return err
			}
			continue
		}
		encoded, err := json.Marshal(val)
		if err != nil {
			return err
		}
		*out = append(*out, newFieldRow(canvasID, epoch, entityKey, path, string(encoded), commitRevision, operationID))
	}
	return nil
}

func newFieldRow(canvasID, epoch, entityKey, path, valueJSON string, commitRevision int64, operationID string) model.CanvasField {
	return model.CanvasField{
		CanvasID:       canvasID,
		Epoch:          epoch,
		EntityKey:      entityKey,
		Path:           path,
		ValueJSON:      valueJSON,
		Deleted:        false,
		CommitRevision: commitRevision,
		OperationID:    operationID,
	}
}

// ObjectSlice coerces a []any or []map[string]any canvas collection slice to []any.
func ObjectSlice(raw any) ([]any, bool) {
	switch list := raw.(type) {
	case []any:
		return list, true
	case []map[string]any:
		out := make([]any, len(list))
		for i, item := range list {
			out[i] = item
		}
		return out, true
	default:
		return nil, false
	}
}

// FlattenDocument decomposes a canvas JSON document into S1 entity and field rows.
// Any existing entity metadata supplies inherited version/generation and preserved tombstones.
func FlattenDocument(canvasID, epoch string, doc map[string]any, commitRevision int64, operationID string, updatedAt time.Time, existing map[string]model.CanvasEntity) ([]model.CanvasEntity, []model.CanvasField, error) {
	if doc == nil {
		return nil, nil, fmt.Errorf("canvas %q document is nil", canvasID)
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	seenEntities := make(map[string]bool)
	var entities []model.CanvasEntity
	var fields []model.CanvasField

	addEntity := func(entityKey string) {
		seenEntities[entityKey] = true
		entities = append(entities, buildEntityRow(canvasID, epoch, entityKey, commitRevision, updatedAt, existing))
	}

	for _, group := range []struct {
		docKey   string
		prefix   string
		orderKey string
	}{
		{docKey: "nodes", prefix: NodeEntityPrefix, orderKey: NodeOrderEntityKey},
		{docKey: "connections", prefix: ConnectionEntityPrefix, orderKey: ConnectionOrderEntityKey},
	} {
		raw, exists := doc[group.docKey]
		if !exists {
			continue
		}
		items, ok := ObjectSlice(raw)
		if !ok {
			if err := appendProjectKey(canvasID, epoch, group.docKey, raw, commitRevision, operationID, addEntity, &fields); err != nil {
				return nil, nil, err
			}
			continue
		}
		order, err := appendCollectionGroup(canvasID, epoch, group.prefix, items, commitRevision, operationID, addEntity, &fields)
		if err != nil {
			return nil, nil, err
		}
		if err := appendOrderRow(canvasID, epoch, group.orderKey, order, commitRevision, operationID, addEntity, &fields); err != nil {
			return nil, nil, err
		}
	}

	for _, key := range sortedKeys(doc) {
		if key == "nodes" || key == "connections" {
			continue
		}
		if key == "nodeOrder" && seenEntities[NodeOrderEntityKey] {
			return nil, nil, fmt.Errorf("canvas %q contains conflicting top-level nodeOrder alongside nodes", canvasID)
		}
		if key == "connectionOrder" && seenEntities[ConnectionOrderEntityKey] {
			return nil, nil, fmt.Errorf("canvas %q contains conflicting top-level connectionOrder alongside connections", canvasID)
		}
		if err := appendProjectKey(canvasID, epoch, key, doc[key], commitRevision, operationID, addEntity, &fields); err != nil {
			return nil, nil, err
		}
	}

	for entityKey, prev := range existing {
		if prev.Deleted && !seenEntities[entityKey] {
			entities = append(entities, prev)
		}
	}
	return entities, fields, nil
}

func appendCollectionGroup(canvasID, epoch, prefix string, items []any, commitRevision int64, operationID string, addEntity func(string), fields *[]model.CanvasField) ([]string, error) {
	order := make([]string, 0, len(items))
	seenIDs := make(map[string]bool, len(items))
	for index, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s item %d in canvas %q is not an object", prefix, index, canvasID)
		}
		id, _ := obj["id"].(string)
		if id == "" {
			return nil, fmt.Errorf("%s item %d in canvas %q is missing id", prefix, index, canvasID)
		}
		if seenIDs[id] {
			return nil, fmt.Errorf("%s duplicate id %q in canvas %q", prefix, id, canvasID)
		}
		seenIDs[id] = true
		order = append(order, id)
		entityKey := prefix + id
		addEntity(entityKey)
		rows, err := FlattenMap(canvasID, epoch, entityKey, obj, commitRevision, operationID)
		if err != nil {
			return nil, err
		}
		*fields = append(*fields, rows...)
	}
	return order, nil
}

func appendOrderRow(canvasID, epoch, orderKey string, order []string, commitRevision int64, operationID string, addEntity func(string), fields *[]model.CanvasField) error {
	addEntity(orderKey)
	encoded, err := json.Marshal(order)
	if err != nil {
		return err
	}
	*fields = append(*fields, newFieldRow(canvasID, epoch, orderKey, "", string(encoded), commitRevision, operationID))
	return nil
}

func appendProjectKey(canvasID, epoch, key string, value any, commitRevision int64, operationID string, addEntity func(string), fields *[]model.CanvasField) error {
	entityKey := ProjectEntityPrefix + key
	addEntity(entityKey)
	rows, err := FlattenValue(canvasID, epoch, entityKey, value, commitRevision, operationID)
	if err != nil {
		return err
	}
	*fields = append(*fields, rows...)
	return nil
}

func buildEntityRow(canvasID, epoch, entityKey string, commitRevision int64, updatedAt time.Time, existing map[string]model.CanvasEntity) model.CanvasEntity {
	version := commitRevision
	generation := commitRevision
	if prev, ok := existing[entityKey]; ok {
		if prev.Version > version {
			version = prev.Version
		}
		if !prev.Deleted && prev.Generation > 0 {
			generation = prev.Generation
		} else if generation == 0 {
			generation = version
		}
	}
	return model.CanvasEntity{
		CanvasID:       canvasID,
		Epoch:          epoch,
		EntityKey:      entityKey,
		Version:        version,
		Generation:     generation,
		Deleted:        false,
		CommitRevision: commitRevision,
		UpdatedAt:      updatedAt,
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

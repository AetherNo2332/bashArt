package fieldsource

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"yingce/backend/internal/model"
)

// AssembleEntity reconstructs one Go value (object map, array, or scalar) from its active field rows.
func AssembleEntity(rows []model.CanvasField) (any, error) {
	sorted := make([]model.CanvasField, 0, len(rows))
	for _, row := range rows {
		if !row.Deleted {
			sorted = append(sorted, row)
		}
	}
	if len(sorted) == 0 {
		return nil, nil
	}
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Path < sorted[j].Path
	})
	if len(sorted) == 1 && sorted[0].Path == "" {
		var value any
		if err := json.Unmarshal([]byte(sorted[0].ValueJSON), &value); err != nil {
			return nil, fmt.Errorf("decode root field %s: %w", sorted[0].EntityKey, err)
		}
		return value, nil
	}
	root := map[string]any{}
	for _, row := range sorted {
		if row.Path == "" {
			continue
		}
		parts, err := DecodePath(row.Path)
		if err != nil {
			return nil, err
		}
		var value any
		if err := json.Unmarshal([]byte(row.ValueJSON), &value); err != nil {
			return nil, fmt.Errorf("decode field %s#%s: %w", row.EntityKey, row.Path, err)
		}
		assignNestedPath(root, parts, value)
	}
	return root, nil
}

func assignNestedPath(root map[string]any, parts []string, value any) {
	current := root
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}

// AssembleDocument reconstructs a full canvas document map from entity metadata and active field rows.
func AssembleDocument(entities []model.CanvasEntity, fields []model.CanvasField) (map[string]any, error) {
	deletedEntities := make(map[string]bool, len(entities))
	for _, entity := range entities {
		if entity.Deleted {
			deletedEntities[entity.EntityKey] = true
		}
	}
	grouped := make(map[string][]model.CanvasField)
	for _, row := range fields {
		if row.Deleted || deletedEntities[row.EntityKey] {
			continue
		}
		grouped[row.EntityKey] = append(grouped[row.EntityKey], row)
	}
	return assembleGroupedFields(grouped)
}

func assembleGroupedFields(grouped map[string][]model.CanvasField) (map[string]any, error) {
	doc := make(map[string]any)
	nodeItems := make(map[string]map[string]any)
	connItems := make(map[string]map[string]any)
	var nodeOrder, connOrder []string
	var hasNodeOrder, hasConnOrder bool

	keys := make([]string, 0, len(grouped))
	for k := range grouped {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		rows := grouped[key]
		switch {
		case key == NodeOrderEntityKey:
			order, ok, err := decodeOrderField(rows)
			if err != nil {
				return nil, err
			}
			nodeOrder, hasNodeOrder = order, ok
		case key == ConnectionOrderEntityKey:
			order, ok, err := decodeOrderField(rows)
			if err != nil {
				return nil, err
			}
			connOrder, hasConnOrder = order, ok
		case strings.HasPrefix(key, NodeEntityPrefix):
			item, err := assembleObjectEntity(key, rows)
			if err != nil {
				return nil, err
			}
			nodeItems[strings.TrimPrefix(key, NodeEntityPrefix)] = item
		case strings.HasPrefix(key, ConnectionEntityPrefix):
			item, err := assembleObjectEntity(key, rows)
			if err != nil {
				return nil, err
			}
			connItems[strings.TrimPrefix(key, ConnectionEntityPrefix)] = item
		case strings.HasPrefix(key, ProjectEntityPrefix):
			val, err := AssembleEntity(rows)
			if err != nil {
				return nil, err
			}
			doc[strings.TrimPrefix(key, ProjectEntityPrefix)] = val
		}
	}
	if hasNodeOrder || len(nodeItems) > 0 {
		doc["nodes"] = buildOrderedCollection(nodeOrder, nodeItems)
	}
	// Drop edges with a missing endpoint before ordering; buildOrderedCollection
	// then keeps the original relative order of all surviving edges.
	dropDanglingConnections(connItems, nodeItems)
	if hasConnOrder || len(connItems) > 0 {
		doc["connections"] = buildOrderedCollection(connOrder, connItems)
	}
	return doc, nil
}

// dropDanglingConnections removes edges whose fromNodeId/toNodeId is absent
// from the live node id set (Project views key connections by node ids, see
// canvas-sync-rebase.ts:99,108).
func dropDanglingConnections(connItems, nodeItems map[string]map[string]any) {
	liveNodeIDs := make(map[string]bool, len(nodeItems))
	for _, node := range nodeItems {
		if id, ok := node["id"].(string); ok && id != "" {
			liveNodeIDs[id] = true
		}
	}
	for id, conn := range connItems {
		fromID, _ := conn["fromNodeId"].(string)
		toID, _ := conn["toNodeId"].(string)
		if !liveNodeIDs[fromID] || !liveNodeIDs[toID] {
			delete(connItems, id)
		}
	}
}

func decodeOrderField(rows []model.CanvasField) ([]string, bool, error) {
	val, err := AssembleEntity(rows)
	if err != nil {
		return nil, false, err
	}
	if val == nil {
		return nil, false, nil
	}
	rawList, ok := val.([]any)
	if !ok {
		return nil, false, fmt.Errorf("invalid order field type %T", val)
	}
	order := make([]string, 0, len(rawList))
	for _, entry := range rawList {
		id, ok := entry.(string)
		if !ok {
			return nil, false, fmt.Errorf("order entry must be string, got %T", entry)
		}
		order = append(order, id)
	}
	return order, true, nil
}

func assembleObjectEntity(entityKey string, rows []model.CanvasField) (map[string]any, error) {
	val, err := AssembleEntity(rows)
	if err != nil {
		return nil, err
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("entity %s assembled as %T instead of object", entityKey, val)
	}
	return obj, nil
}

func buildOrderedCollection(order []string, items map[string]map[string]any) []any {
	seen := make(map[string]bool, len(items))
	result := make([]any, 0, len(items))
	for _, id := range order {
		if item, exists := items[id]; exists && !seen[id] {
			seen[id] = true
			result = append(result, item)
		}
	}
	var extra []string
	for id := range items {
		if !seen[id] {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	for _, id := range extra {
		result = append(result, items[id])
	}
	return result
}

// JSONEqualDocuments compares two document maps by canonical JSON value equality.
func JSONEqualDocuments(left, right map[string]any) (bool, error) {
	normLeft, err := normalizeDocumentJSON(left)
	if err != nil {
		return false, err
	}
	normRight, err := normalizeDocumentJSON(right)
	if err != nil {
		return false, err
	}
	return reflect.DeepEqual(normLeft, normRight), nil
}

func normalizeDocumentJSON(doc map[string]any) (any, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

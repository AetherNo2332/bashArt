package storyboard

import (
	"reflect"
	"sort"
)

// ChangedFields lists the changed keys of two row or board projections. The
// excluded key is the identity field the caller already reports separately.
func ChangedFields(before, after map[string]any, excluded string) []string {
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	fields := []string{}
	for key := range keys {
		old, oldExists := before[key]
		value, exists := after[key]
		if key != excluded && (oldExists != exists || !reflect.DeepEqual(old, value)) {
			fields = append(fields, key)
		}
	}
	sort.Strings(fields)
	return fields
}

// RowDiff lists changed rows with their changed fields, created rows and
// removed row IDs. Removed IDs stay in document order.
func RowDiff(beforeRows, rows []map[string]any) (changes []any, created []any, removed []string) {
	oldByID, newByID := map[string]map[string]any{}, map[string]map[string]any{}
	for _, row := range beforeRows {
		oldByID[text(row["id"])] = row
	}
	changes, created = []any{}, []any{}
	for _, row := range rows {
		id := text(row["id"])
		newByID[id] = row
		previous, exists := oldByID[id]
		if !exists {
			created = append(created, map[string]any{"rowId": id, "shotNumber": row["shotNumber"]})
			continue
		}
		if fields := ChangedFields(previous, row, "id"); len(fields) > 0 {
			changes = append(changes, map[string]any{"rowId": id, "shotNumber": row["shotNumber"], "changedFields": fields})
		}
	}
	removed = []string{}
	for _, row := range beforeRows {
		id := text(row["id"])
		if _, exists := newByID[id]; !exists {
			removed = append(removed, id)
		}
	}
	return changes, created, removed
}

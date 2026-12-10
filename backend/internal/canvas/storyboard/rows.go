package storyboard

import "errors"

// Row status values shared by the storyboard document and the Agent tools.
const (
	StatusIdle    = "idle"
	StatusLoading = "loading"
	StatusSuccess = "success"
	StatusError   = "error"
)

// DirectWriteManagedFields are the row fields write_rows must not replace on
// existing rows: lock state, media review flags and material bindings belong to
// their own actions.
var DirectWriteManagedFields = []string{"locked", "mediaReview", "assets", "assetBindings", "characters"}

var (
	// ErrProtectedRows rejects removing anything but unlocked, unbound tail rows.
	ErrProtectedRows = errors.New("storyboard: only unlocked, unbound tail rows can be removed")
	// ErrRowGenerating rejects removing or rewriting a row whose generation is
	// still in flight.
	ErrRowGenerating = errors.New("storyboard: row generation is still in flight")
)

// RowUpdate is one row patch of a write_rows batch.
type RowUpdate struct {
	RowID string
	Patch map[string]any
}

// RowStatus returns the row's generation status, empty when unset.
func RowStatus(row map[string]any) string { return text(row["status"]) }

// RowLoading reports whether the row is still generating.
func RowLoading(row map[string]any) bool { return RowStatus(row) == StatusLoading }

// RowLocked reports whether the user locked the row against Agent edits.
func RowLocked(row map[string]any) bool {
	locked, _ := row["locked"].(bool)
	return locked
}

// LockedRows indexes the lock state of every row by row ID.
func LockedRows(rows []map[string]any) map[string]bool {
	result := make(map[string]bool, len(rows))
	for _, row := range rows {
		result[text(row["id"])] = RowLocked(row)
	}
	return result
}

// ValidateRowIDs rejects unknown, empty and duplicated row identifiers. It
// never guesses a row from shot numbers or positions.
func ValidateRowIDs(rows []map[string]any, ids []string) error {
	known, seen := make(map[string]bool, len(rows)), make(map[string]bool, len(ids))
	for _, row := range rows {
		known[text(row["id"])] = true
	}
	invalid, duplicate := []string{}, []string{}
	invalidSeen, duplicateSeen := map[string]bool{}, map[string]bool{}
	for _, id := range ids {
		if (id == "" || !known[id]) && !invalidSeen[id] {
			invalid = append(invalid, id)
			invalidSeen[id] = true
		}
		if seen[id] && !duplicateSeen[id] {
			duplicate = append(duplicate, id)
			duplicateSeen[id] = true
		}
		seen[id] = true
	}
	if len(invalid)+len(duplicate) == 0 {
		return nil
	}
	return &RowIDError{Invalid: invalid, Duplicate: duplicate}
}

// RowHasBindings reports whether the row already carries generated outputs,
// previs data, material bindings or an edge connected to its row handle.
func RowHasBindings(doc map[string]any, nodeID string, row map[string]any) bool {
	if text(row["imageNodeId"]) != "" || text(row["videoNodeId"]) != "" || text(row["previsSceneId"]) != "" || text(row["previsSnapshotUrl"]) != "" ||
		len(mapsOf(row["assetBindings"])) != 0 || len(mapsOf(row["characters"])) != 0 {
		return true
	}
	handle := "row:" + text(row["id"])
	for _, edge := range mapsOf(doc["connections"]) {
		if (text(edge["fromNodeId"]) == nodeID && text(edge["fromHandleId"]) == handle) || (text(edge["toNodeId"]) == nodeID && text(edge["toHandleId"]) == handle) {
			return true
		}
	}
	return false
}

// ValidateTailRemoval accepts only the trailing rows, in original order, and
// only when they are unlocked, idle and free of bindings.
func ValidateTailRemoval(doc map[string]any, nodeID string, rows []map[string]any, removeIDs []string) error {
	if len(removeIDs) == 0 {
		return nil
	}
	start := len(rows) - len(removeIDs)
	if start < 0 {
		return ErrProtectedRows
	}
	for index, row := range rows[start:] {
		if text(row["id"]) != removeIDs[index] || RowLocked(row) || RowLoading(row) || RowHasBindings(doc, nodeID, row) {
			return ErrProtectedRows
		}
	}
	return nil
}

// ValidateDirectUpdates applies the write_rows field policy to every patch
// before anything is mutated.
func ValidateDirectUpdates(updates []RowUpdate, locked map[string]bool, managed []string) error {
	for _, update := range updates {
		if locked[update.RowID] {
			return fieldError("updates.rowId", "locked", "镜头已锁定，整批未执行")
		}
		for _, key := range managed {
			if _, exists := update.Patch[key]; exists {
				return fieldError("updates.patch."+key, "managed_field", "write_rows 保留现有镜头的锁定和素材字段")
			}
		}
	}
	return nil
}

// ValidateSelectedRemoval rejects removing rows still generating.
func ValidateSelectedRemoval(rows []map[string]any, selected map[string]bool) error {
	for _, row := range rows {
		if selected[text(row["id"])] && RowLoading(row) {
			return ErrRowGenerating
		}
	}
	return nil
}

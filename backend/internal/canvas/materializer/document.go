package materializer

import "yingce/backend/internal/canvas/commands"

// consumer mirrors the task facade's Consumer wire contract persisted in
// CanvasTaskBinding.ConsumerJSON. The task package owns that DTO; a local copy
// keeps this canvas domain package free of the capability facade import.
type consumer struct {
	Kind         string `json:"kind,omitempty"`
	RowID        string `json:"rowId,omitempty"`
	Field        string `json:"field,omitempty"`
	OutputNodeID string `json:"outputNodeId,omitempty"`
}

func findNode(doc commands.Document, id string) map[string]any {
	for _, n := range objectList(doc["nodes"]) {
		if str(n["id"]) == id {
			return n
		}
	}
	return nil
}

func metadata(n map[string]any) map[string]any {
	m, _ := n["metadata"].(map[string]any)
	if m == nil {
		m = map[string]any{}
		n["metadata"] = m
	}
	return m
}

func objectList(v any) []map[string]any {
	result := []map[string]any{}
	switch a := v.(type) {
	case []any:
		for _, item := range a {
			if n, ok := item.(map[string]any); ok {
				result = append(result, n)
			}
		}
	case []map[string]any:
		return a
	}
	return result
}

func str(v any) string { s, _ := v.(string); return s }

func consumerRow(node map[string]any, c consumer) map[string]any {
	key := "storyboard"
	if c.Kind == "batch" {
		key = "batchTable"
	}
	table, _ := metadata(node)[key].(map[string]any)
	for _, row := range objectList(table["rows"]) {
		if str(row["id"]) == c.RowID {
			return row
		}
	}
	return nil
}

package agentadapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// SkillDir is the reserved legacy namespace rejected by prewarm.
const SkillDir = "skill"

// LocalID returns a submap node's name within its parent directory.
func LocalID(scopeID, nodeID string) string {
	if scopeID != "" && strings.HasPrefix(nodeID, scopeID+"__") {
		return strings.TrimPrefix(nodeID, scopeID+"__")
	}
	return nodeID
}

// StringIDs preserves the string coercion used by JSON field views.
func StringIDs(value any) []string {
	switch values := value.(type) {
	case []any:
		ids := make([]string, 0, len(values))
		for _, item := range values {
			id := strings.TrimSpace(fmt.Sprint(item))
			if id != "" && id != "<nil>" {
				ids = append(ids, id)
			}
		}
		return ids
	case []string:
		ids := make([]string, 0, len(values))
		for _, item := range values {
			if id := strings.TrimSpace(item); id != "" {
				ids = append(ids, id)
			}
		}
		return ids
	}
	return nil
}

// DedupeStrings removes duplicates while preserving order, including empty values.
func DedupeStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// EncodeArgs encodes tool arguments without HTML escaping.
func EncodeArgs[V any](args map[string]V) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(args); err != nil {
		return "{}"
	}
	return string(bytes.TrimSuffix(buffer.Bytes(), []byte("\n")))
}

// FileNodePath identifies the read-only body of an uploaded resource.
func FileNodePath(nodeID string) string {
	return "./file/" + nodeID + ".txt"
}

func ResourceReferenceHint(nodeID string) string {
	return "cat " + FileNodePath(nodeID) + "（只读视图）"
}

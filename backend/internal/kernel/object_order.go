package kernel

import (
	"fmt"
	"strings"
)

// ObjectOrder projects the IDs of object entries without sorting or deduping.
// JSON-decoded and directly constructed object arrays keep the same ordering.
func ObjectOrder(value any) []string {
	result := []string{}
	appendObject := func(item map[string]any) {
		id := strings.TrimSpace(fmt.Sprint(item["id"]))
		if id == "<nil>" {
			id = ""
		}
		result = append(result, id)
	}
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			if object, ok := item.(map[string]any); ok {
				appendObject(object)
			}
		}
	case []map[string]any:
		for _, item := range items {
			appendObject(item)
		}
	}
	return result
}

// SameObjectOrder compares positional IDs, including empty and repeated IDs.
func SameObjectOrder(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i, id := range left {
		if right[i] != id {
			return false
		}
	}
	return true
}

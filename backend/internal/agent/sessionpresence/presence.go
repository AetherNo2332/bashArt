// Package sessionpresence projects ephemeral tool activity without knowing the
// business realtime hub or importing the canvas domain.
package sessionpresence

import (
	"encoding/json"
	"reflect"
	"strings"
)

type Presence struct {
	RunID   string   `json:"runId"`
	NodeIDs []string `json:"nodeIds"`
	Phase   string   `json:"phase"`
}
type Publisher interface {
	PublishPresence(userID, scopeID string, presence Presence)
}
type ToolFacts struct{ Write, ReadOnly, Director, WriteCall bool }

func addIDs(value any, ids *[]string) {
	switch typed := value.(type) {
	case string:
		*ids = append(*ids, typed)
	case []any:
		for _, item := range typed {
			if id, ok := item.(string); ok {
				*ids = append(*ids, id)
			}
		}
	}
}

func walk(value any, depth int, ids *[]string) {
	if depth > 4 {
		return
	}
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			lower := strings.ToLower(key)
			if strings.HasSuffix(lower, "nodeid") || strings.HasSuffix(lower, "nodeids") {
				addIDs(item, ids)
			} else if key == "ops" {
				items, _ := item.([]any)
				for _, op := range items {
					if object, ok := op.(map[string]any); ok {
						addIDs(object["id"], ids)
						walk(object, depth+1, ids)
					}
				}
			}
		}
	case []any:
		for _, item := range typed {
			walk(item, depth+1, ids)
		}
	}
}

func NodeIDs(arguments string) []string {
	var args any
	if json.Unmarshal([]byte(arguments), &args) != nil {
		return nil
	}
	ids := []string{}
	walk(args, 0, &ids)
	return ids
}

func available(publisher Publisher) bool {
	if publisher == nil {
		return false
	}
	v := reflect.ValueOf(publisher)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !v.IsNil()
	default:
		return true
	}
}

func Publish(publisher Publisher, userID, runID, scopeID, name, arguments string, facts ToolFacts) {
	if !available(publisher) || scopeID == "" {
		return
	}
	phase := Phase(name, facts.Write, facts.ReadOnly)
	if facts.Director && !facts.WriteCall {
		phase = "reading"
	}
	if phase == "" {
		return
	}
	ids := NodeIDs(arguments)
	if phase == "reading" && len(ids) == 0 {
		return
	}
	publisher.PublishPresence(userID, scopeID, Presence{RunID: runID, NodeIDs: ids, Phase: phase})
}

func Phase(name string, write, readOnly bool) string {
	if write {
		return "editing"
	}
	if readOnly && strings.HasPrefix(name, "canvas_") {
		return "reading"
	}
	return ""
}

func Idle(publisher Publisher, userID, runID, scopeID string) {
	if !available(publisher) || scopeID == "" {
		return
	}
	publisher.PublishPresence(userID, scopeID, Presence{RunID: runID, Phase: "idle"})
}

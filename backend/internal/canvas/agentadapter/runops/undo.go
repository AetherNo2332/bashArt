package runops

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
)

// UndoMutation is the durable evidence used to compute a run's inverse write set.
type UndoMutation struct {
	ID, Status, BeforeJSON, AfterJSON string
	HasSubmittedTask                  bool
}
type UndoResult struct {
	Revision        int64    `json:"revision"`
	RestoredNodeIDs []string `json:"restoredNodeIds"`
}
type cloudAgentUndoValue struct {
	raw     any
	present bool
}
type cloudAgentUndoEntry struct {
	base, final cloudAgentUndoValue
	interleaved bool
}

func UndoDocument(chain []UndoMutation, live json.RawMessage) (json.RawMessage, []string, error) {
	if err := ValidateUndoChain(chain); err != nil {
		return nil, nil, err
	}
	doc, err := creationDocument(string(live))
	if err != nil {
		return nil, nil, err
	}
	next, ids, err := cloudAgentUndoDocument(chain, doc)
	if err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(next)
	return raw, ids, err
}
func ValidateUndoChain(chain []UndoMutation) error {
	if len(chain) == 0 {
		return kernel.NotFound("本次运行没有可撤销的画布修改")
	}
	for _, mutation := range chain {
		if mutation.HasSubmittedTask {
			return kernel.BadAuthRequest("本次运行已提交生成任务，不能撤销；任务不会取消或退款")
		}
		if mutation.Status != "applied" || mutation.BeforeJSON == "" || mutation.AfterJSON == "" {
			return kernel.BadAuthRequest("本次运行有画布修改未保留完整撤销锚点，无法撤销")
		}
	}
	return nil
}
func RunFinished(status string) bool {
	switch status {
	case "completed", "failed", "cancelled", "rejected":
		return true
	}
	return false
}

var cloudAgentCanvasUIKeys = canvasruntime.CloudAgentCanvasUIKeys
var cloudAgentCanvasContent = canvasruntime.CloudAgentCanvasContent

func creationDocument(raw string) (map[string]any, error) {
	encoded, err := canvasapp.Document(json.RawMessage(raw))
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	err = json.Unmarshal(encoded, &doc)
	return doc, err
}
func creationMaps(value any) []map[string]any {
	result := []map[string]any{}
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				result = append(result, m)
			}
		}
	case []map[string]any:
		return items
	}
	return result
}
func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func cloudAgentUndoDocument(chain []UndoMutation, live map[string]any) (map[string]any, []string, error) {
	entries, order, baseOrder, finalOrder, err := cloudAgentUndoEntriesFromChain(chain)
	if err != nil {
		return nil, nil, err
	}
	changes, restored, conflicts := cloudAgentUndoChanges(entries, order, cloudAgentUndoEntities(live))
	if len(conflicts) > 0 {
		ids := []string{}
		for _, key := range conflicts {
			_, id, _ := strings.Cut(key, ":")
			ids = append(ids, id)
		}
		return nil, nil, kernel.AgentUndoConflict("Agent 修改过的内容之后又被编辑过，未执行撤销", map[string]any{"entityKeys": conflicts, "ids": ids})
	}
	if len(changes.Entities) == 0 && len(changes.Fields) == 0 {
		return nil, nil, kernel.NotFound("本次运行的画布修改已经不存在，无需撤销")
	}
	next, err := commands.ApplyChanges(live, changes)
	if err != nil {
		return nil, nil, err
	}
	// Restore a reorder the run made only while the live canvas still shows it.
	liveOrder := cloudAgentUndoOrders(live)
	for _, field := range []string{"nodes", "connections"} {
		if ordered, ok := cloudAgentUndoRestoreOrder(next[field], baseOrder[field], finalOrder[field], liveOrder[field]); ok {
			next[field] = ordered
		}
	}
	return next, restored, nil
}

// cloudAgentUndoEntriesFromChain folds the run's mutations into one entry per
// entity (its state before the run and after it), marking entities another
// writer touched between the run's own mutations as interleaved.
func cloudAgentUndoEntriesFromChain(chain []UndoMutation) (map[string]*cloudAgentUndoEntry, []string, map[string][]string, map[string][]string, error) {
	entries := map[string]*cloudAgentUndoEntry{}
	order := []string{}
	var baseOrder, finalOrder map[string][]string
	for index, mutation := range chain {
		before, err := creationDocument(mutation.BeforeJSON)
		if err != nil {
			return nil, nil, nil, nil, kernel.BadAuthRequest("本次运行的撤销快照无效")
		}
		after, err := creationDocument(mutation.AfterJSON)
		if err != nil {
			return nil, nil, nil, nil, kernel.BadAuthRequest("本次运行的撤销快照无效")
		}
		if index == 0 {
			baseOrder = cloudAgentUndoOrders(before)
		}
		if index == len(chain)-1 {
			finalOrder = cloudAgentUndoOrders(after)
		}
		order = cloudAgentUndoFoldMutation(entries, order, cloudAgentUndoEntities(before), cloudAgentUndoEntities(after))
	}
	return entries, order, baseOrder, finalOrder, nil
}

func cloudAgentUndoFoldMutation(entries map[string]*cloudAgentUndoEntry, order []string, beforeEntities, afterEntities map[string]cloudAgentUndoValue) []string {
	keys := map[string]bool{}
	for key := range beforeEntities {
		keys[key] = true
	}
	for key := range afterEntities {
		keys[key] = true
	}
	for key := range keys {
		b, a := beforeEntities[key], afterEntities[key]
		if cloudAgentUndoSame(key, b, a) {
			continue
		}
		entry := entries[key]
		if entry == nil {
			entry = &cloudAgentUndoEntry{base: b}
			entries[key] = entry
			order = append(order, key)
		} else if !cloudAgentUndoSame(key, b, entry.final) {
			entry.interleaved = true
		}
		entry.final = a
	}
	return order
}

// cloudAgentUndoChanges builds the change set that restores each entity the run
// changed, provided the live canvas still shows the run's final state; any
// other entity is reported as a conflict.
func cloudAgentUndoChanges(entries map[string]*cloudAgentUndoEntry, order []string, liveEntities map[string]cloudAgentUndoValue) (commands.ChangeSet, []string, []string) {
	changes := commands.ChangeSet{Entities: []commands.EntityChange{}, Fields: map[string]commands.FieldChange{}}
	conflicts, restored := []string{}, []string{}
	sort.Strings(order)
	for _, key := range order {
		entry := entries[key]
		if cloudAgentUndoSame(key, entry.base, entry.final) {
			continue
		}
		if entry.interleaved || !cloudAgentUndoSame(key, liveEntities[key], entry.final) {
			conflicts = append(conflicts, key)
			continue
		}
		group, id, _ := strings.Cut(key, ":")
		if group == "node" {
			restored = append(restored, id)
		}
		if group == "project" {
			if entry.base.present {
				changes.Fields[id] = commands.FieldChange{Value: entry.base.raw}
			} else {
				changes.Fields[id] = commands.FieldChange{Delete: true}
			}
			continue
		}
		if entry.base.present {
			value, _ := entry.base.raw.(map[string]any)
			changes.Entities = append(changes.Entities, commands.EntityChange{Key: key, Value: value})
		} else {
			changes.Entities = append(changes.Entities, commands.EntityChange{Key: key, Delete: true})
		}
	}
	return changes, restored, conflicts
}

func cloudAgentUndoEntities(doc map[string]any) map[string]cloudAgentUndoValue {
	out := map[string]cloudAgentUndoValue{}
	for _, group := range []struct{ field, prefix string }{{"nodes", "node:"}, {"connections", "connection:"}} {
		for _, item := range creationMaps(doc[group.field]) {
			if id := stringValue(item["id"]); id != "" {
				out[group.prefix+id] = cloudAgentUndoValue{raw: item, present: true}
			}
		}
	}
	for key, value := range doc {
		if key == "nodes" || key == "connections" || cloudAgentCanvasUIKeys[key] {
			continue
		}
		out["project:"+key] = cloudAgentUndoValue{raw: value, present: true}
	}
	return out
}

func cloudAgentUndoSame(key string, left, right cloudAgentUndoValue) bool {
	if left.present != right.present {
		return false
	}
	if !left.present {
		return true
	}
	if strings.HasPrefix(key, "node:") {
		return cpapp.CreationHash(cloudAgentUndoNodeContent(left.raw)) == cpapp.CreationHash(cloudAgentUndoNodeContent(right.raw))
	}
	return cpapp.CreationHash(left.raw) == cpapp.CreationHash(right.raw)
}

func cloudAgentUndoNodeContent(node any) any {
	projected := creationMaps(cloudAgentCanvasContent(map[string]any{"nodes": []any{node}})["nodes"])
	if len(projected) != 1 {
		return node
	}
	return projected[0]
}

func cloudAgentUndoOrders(doc map[string]any) map[string][]string {
	out := map[string][]string{}
	for _, field := range []string{"nodes", "connections"} {
		ids := []string{}
		for _, item := range creationMaps(doc[field]) {
			ids = append(ids, stringValue(item["id"]))
		}
		out[field] = ids
	}
	return out
}

// relativeOrder keeps the ids present in both lists, in the order of from.
func cloudAgentUndoRelativeOrder(from, other []string) []string {
	keep := map[string]bool{}
	for _, id := range other {
		keep[id] = true
	}
	out := []string{}
	for _, id := range from {
		if keep[id] {
			out = append(out, id)
		}
	}
	return out
}

func cloudAgentUndoRestoreOrder(items any, base, final, live []string) ([]any, bool) {
	if reflect.DeepEqual(cloudAgentUndoRelativeOrder(base, final), cloudAgentUndoRelativeOrder(final, base)) {
		return nil, false
	}
	if !reflect.DeepEqual(cloudAgentUndoRelativeOrder(live, final), cloudAgentUndoRelativeOrder(final, live)) {
		return nil, false
	}
	rank := map[string]int{}
	for index, id := range base {
		rank[id] = index
	}
	list := creationMaps(items)
	// Base items move back into base order; items absent from base keep their slot.
	positions, ranked := []int{}, []map[string]any{}
	for index, item := range list {
		if _, ok := rank[stringValue(item["id"])]; ok {
			positions = append(positions, index)
			ranked = append(ranked, item)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return rank[stringValue(ranked[i]["id"])] < rank[stringValue(ranked[j]["id"])] })
	out := make([]any, len(list))
	for index, item := range list {
		out[index] = item
	}
	for index, position := range positions {
		out[position] = ranked[index]
	}
	return out, true
}

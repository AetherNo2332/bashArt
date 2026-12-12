package canvasruntime

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func canvasCommandLockedReferrers(doc map[string]any, removed map[string]bool) []string {
	blocked := make([]string, 0)
	for _, node := range creationMaps(doc["nodes"]) {
		id := stringValue(node["id"])
		if removed[id] || !canvasCommandLocked(node) {
			continue
		}
		if canvasCommandNodeReferencesAny(node, removed) {
			title := strings.TrimSpace(stringValue(node["title"]))
			if title == "" {
				title = id
			}
			blocked = append(blocked, title+"（"+id+"）")
		}
	}
	sort.Strings(blocked)
	return blocked
}

func canvasCommandNodeReferencesAny(node map[string]any, removed map[string]bool) bool {
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		return false
	}
	return canvasCommandReferenceObjectMatches(meta, removed)
}

func canvasCommandReferenceObjectMatches(object map[string]any, removed map[string]bool) bool {
	for key, value := range object {
		if canvasCommandReferenceValueMatches(key, value, removed) {
			return true
		}
	}
	return false
}

func canvasCommandReferenceValueMatches(key string, value any, removed map[string]bool) bool {
	switch typed := value.(type) {
	case string:
		return (strings.HasSuffix(key, "NodeId") || key == "primaryImageId" || key == "batchRootId") && removed[typed]
	case []any:
		return canvasCommandReferenceListMatches(key, typed, removed)
	case map[string]any:
		return canvasCommandReferenceObjectMatches(typed, removed)
	default:
		return false
	}
}

func canvasCommandReferenceListMatches(key string, items []any, removed map[string]bool) bool {
	for _, item := range items {
		switch entry := item.(type) {
		case string:
			if (strings.HasSuffix(key, "NodeIds") || key == "batchChildIds") && removed[entry] {
				return true
			}
		case map[string]any:
			if (key == "assetBindings" || key == "referenceBindings" || key == "inputBindings") && removed[stringValue(entry["nodeId"])] {
				return true
			}
			if canvasCommandReferenceObjectMatches(entry, removed) {
				return true
			}
		}
	}
	return false
}

func canvasCommandCloneNode(source map[string]any, id, title string, keepScope, keepReferences bool) (map[string]any, error) {
	encoded, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	var clone map[string]any
	if err := json.Unmarshal(encoded, &clone); err != nil {
		return nil, err
	}
	clone["id"] = id
	clone["title"] = title
	if position, ok := clone["position"].(map[string]any); ok {
		if x, ok := position["x"].(float64); ok {
			position["x"] = x + canvasCommandCopyOffset
		}
		if y, ok := position["y"].(float64); ok {
			position["y"] = y + canvasCommandCopyOffset
		}
	}
	meta, _ := clone["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		clone["metadata"] = meta
	}
	remove := []string{
		"taskId", "generationTaskId", "assetId", "storageKey", "resourceId", "currentMediaVersionId",
		"mediaVersions", "media", "output", "agentDraftRunId", "batchRootId", "batchChildIds",
		"locked", "parentId",
	}
	if !keepReferences {
		remove = append(remove,
			"referenceNodeIds", "referenceTextNodeIds", "videoStartFrameNodeId", "videoEndFrameNodeId",
			"generationSettings", "inputBindings", "referenceBindings", "assetBindings",
		)
	}
	for _, key := range remove {
		delete(meta, key)
	}
	delete(clone, "parentId")
	if !keepScope {
		delete(clone, "scopeId")
	}
	return clone, nil
}

// canvasCommandRemapReferences 在副本子树内重映射引用；指向子树外的引用被删除并计数。
func canvasCommandRemapReferences(node map[string]any, idMap map[string]string) int {
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		return 0
	}
	dropped := 0
	canvasCommandRemapObject(meta, idMap, &dropped)
	return dropped
}

func canvasCommandRemapObject(object map[string]any, idMap map[string]string, dropped *int) {
	for key, value := range object {
		switch typed := value.(type) {
		case string:
			canvasCommandRemapStringField(object, key, typed, idMap, dropped)
		case []any:
			object[key] = canvasCommandRemapList(key, typed, idMap, dropped)
		case map[string]any:
			canvasCommandRemapObject(typed, idMap, dropped)
		}
	}
}

func canvasCommandRemapStringField(object map[string]any, key, value string, idMap map[string]string, dropped *int) {
	if key == "parentId" || key == "scopeId" {
		return
	}
	if !strings.HasSuffix(key, "NodeId") && key != "primaryImageId" && key != "batchRootId" {
		return
	}
	if mapped, ok := idMap[value]; ok {
		object[key] = mapped
	} else if value != "" {
		delete(object, key)
		*dropped++
	}
}

func canvasCommandRemapList(key string, items []any, idMap map[string]string, dropped *int) []any {
	next := make([]any, 0, len(items))
	for _, item := range items {
		switch entry := item.(type) {
		case string:
			if strings.HasSuffix(key, "NodeIds") || key == "batchChildIds" {
				if mapped, ok := idMap[entry]; ok {
					next = append(next, mapped)
				} else {
					*dropped++
				}
				continue
			}
			next = append(next, entry)
		case map[string]any:
			if key == "referenceBindings" || key == "inputBindings" || key == "assetBindings" {
				nodeID := stringValue(entry["nodeId"])
				if mapped, ok := idMap[nodeID]; ok {
					entry["nodeId"] = mapped
				} else if nodeID != "" {
					*dropped++
					continue
				}
			}
			canvasCommandRemapObject(entry, idMap, dropped)
			next = append(next, entry)
		default:
			next = append(next, item)
		}
	}
	return next
}

func canvasCommandTitleTaken(doc map[string]any, scopeID, title, exceptID string) bool {
	want := strings.TrimSpace(title)
	if want == "" {
		return false
	}
	for _, node := range creationMaps(doc["nodes"]) {
		if stringValue(node["id"]) == exceptID {
			continue
		}
		if strings.TrimSpace(stringValue(node["scopeId"])) != scopeID {
			continue
		}
		if strings.TrimSpace(stringValue(node["title"])) == want {
			return true
		}
	}
	return false
}

func canvasCommandLoadCounters(doc map[string]any) map[string]int64 {
	counters := map[string]int64{}
	raw, _ := doc["idCounters"].(map[string]any)
	for key, value := range raw {
		switch typed := value.(type) {
		case float64:
			counters[key] = int64(typed)
		case int64:
			counters[key] = typed
		case int:
			counters[key] = int64(typed)
		case json.Number:
			number, _ := typed.Int64()
			counters[key] = number
		}
	}
	return counters
}

func canvasCommandStoreCounters(doc map[string]any, counters map[string]int64) {
	if len(counters) == 0 {
		return
	}
	raw := make(map[string]any, len(counters))
	for key, value := range counters {
		raw[key] = value
	}
	doc["idCounters"] = raw
}

// canvasCommandIDIndex 报告 id 是否属于 prefix 的 "{prefix}-{N}" 命名空间并返回序号。
// 非该形态的历史 ID 不参与计数，任何路径都不挤占序号空间。
func canvasCommandIDIndex(id, prefix string) (int64, bool) {
	if !strings.HasPrefix(id, prefix+"-") {
		return 0, false
	}
	rest := strings.TrimPrefix(id, prefix+"-")
	index, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return 0, false
	}
	return index, true
}

// canvasCommandReserveID 登记一个不是本分配器产出的 ID（模型显式指定、或从别处继承），
// 同时按需推高 counters 的高水位，并把号收进 reserved 供本批扫描防重。
//
// 只推进现有的 map[string]int64 计数器，不引入第二套 int/int64 发号源；连线 ID 是
// 字段投影的显示产物，不落文档、不占编号段，因此不参与 reserve。
func canvasCommandReserveID(counters map[string]int64, reserved map[string]struct{}, id string) {
	if strings.TrimSpace(id) == "" {
		return
	}
	if reserved != nil {
		reserved[id] = struct{}{}
	}
	if prefix, index, ok := canvasCommandSplitReservedID(id); ok && index > counters[prefix] {
		counters[prefix] = index
	}
}

// canvasCommandSplitReservedID 按贪婪规则拆 "{prefix}-{N}"：最后一个 "-数字" 是序号，
// 前面全是 prefix，所以 batch-row-3 的 prefix 是 batch-row、序号是 3。
func canvasCommandSplitReservedID(id string) (string, int64, bool) {
	cut := strings.LastIndex(id, "-")
	if cut <= 0 || cut == len(id)-1 {
		return "", 0, false
	}
	index, err := strconv.ParseInt(id[cut+1:], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return id[:cut], index, true
}

// canvasCommandHasID 报告 id 是否已被占用：包括文档现存节点、本批 reserve 登记号，
// 以及本批已分配但尚未写回 doc 的号（由调用方在 allocate 后同步 reserve）。
func canvasCommandHasID(doc map[string]any, reserved map[string]struct{}, id string) bool {
	if strings.TrimSpace(id) == "" {
		return false
	}
	if _, ok := reserved[id]; ok {
		return true
	}
	for _, node := range creationMaps(doc["nodes"]) {
		if stringValue(node["id"]) == id {
			return true
		}
	}
	return false
}

// canvasCommandReservedIndexTaken 报告 prefix 的第 index 号是否已被本批 reserve 占位。
func canvasCommandReservedIndexTaken(reserved []map[string]struct{}, prefix string, index int64) bool {
	want := fmt.Sprintf("%s-%d", prefix, index)
	for _, set := range reserved {
		if _, ok := set[want]; ok {
			return true
		}
	}
	return false
}

func canvasCommandNextID(doc map[string]any, counters map[string]int64, prefix string) string {
	return canvasCommandNextIDIn(doc, counters, creationMaps(doc["nodes"]), prefix)
}

// canvasCommandNextIDIn 分配 prefix 的下一个顺序号。reserved 是本批占位集合：
// 外部指定的号即使还不在 doc["nodes"] 里，也参与高水位与防重扫描，保证同批不会
// 再次发出同一个号。高水位只增不减，flush 仍由 canvasCommandStoreCounters 负责。
func canvasCommandNextIDIn(doc map[string]any, counters map[string]int64, nodes []map[string]any, prefix string, reserved ...map[string]struct{}) string {
	max := counters[prefix]
	for _, node := range nodes {
		id := stringValue(node["id"])
		if index, ok := canvasCommandIDIndex(id, prefix); ok && index > max {
			max = index
		}
	}
	for _, set := range reserved {
		for id := range set {
			if index, ok := canvasCommandIDIndex(id, prefix); ok && index > max {
				max = index
			}
		}
	}
	index := max + 1
	for canvasCommandReservedIndexTaken(reserved, prefix, index) {
		index++
	}
	counters[prefix] = index
	id := fmt.Sprintf("%s-%d", prefix, index)
	if len(reserved) > 0 && reserved[0] != nil {
		reserved[0][id] = struct{}{}
	}
	return id
}

func canvasCommandNextPosition(doc map[string]any, scopeID string) map[string]any {
	count := 0
	for _, node := range creationMaps(doc["nodes"]) {
		if strings.TrimSpace(stringValue(node["scopeId"])) == scopeID {
			count++
		}
	}
	x := 80.0 + float64(count%4)*320
	y := 80.0 + float64(count/4)*240
	if scopeID != "" {
		x = 40.0 + float64(count%3)*280
		y = 40.0 + float64(count/3)*200
	}
	return map[string]any{"x": x, "y": y}
}

func canvasCommandCloneDocument(doc map[string]any) (map[string]any, error) {
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var clone map[string]any
	if err := json.Unmarshal(encoded, &clone); err != nil {
		return nil, err
	}
	return clone, nil
}

func canvasCommandFieldPaths(fs *canvasCommandFS) []string {
	paths := make([]string, 0, len(fs.Nodes)*4)
	for _, entry := range fs.Nodes {
		promptAlias := false
		for _, field := range canvasCommandFields(entry) {
			paths = append(paths, entry.Path+field.Key+canvasCommandFieldExtension(field))
			if field.Key == "prompt" {
				promptAlias = true
			}
		}
		if canvasCommandIsMediaNode(entry) && !promptAlias {
			paths = append(paths, entry.Path+"prompt.txt")
		}
	}
	sort.Strings(paths)
	return paths
}

func cloudAgentCleanNodeReferences(node map[string]any, removed map[string]bool) {
	if removed[stringValue(node["parentId"])] {
		delete(node, "parentId")
	}
	meta := cloudAgentNodeMetadata(node)
	cloudAgentCleanReferenceObject(meta, removed)
}
func cloudAgentCleanReferenceObject(object map[string]any, removed map[string]bool) {
	for key, value := range object {
		switch typed := value.(type) {
		case map[string]any:
			cloudAgentCleanReferenceObject(typed, removed)
		case []any:
			values := make([]any, 0, len(typed))
			for _, entry := range typed {
				if s, ok := entry.(string); ok && (strings.HasSuffix(key, "NodeIds") || key == "batchChildIds") && removed[s] {
					continue
				}
				if entryMap, ok := entry.(map[string]any); ok {
					// Every declared binding array is dropped as a whole entry: leaving the
					// entry behind with a dangling nodeId keeps a deleted node referenced.
					if (key == "assetBindings" || key == "referenceBindings" || key == "inputBindings") && removed[stringValue(entryMap["nodeId"])] {
						continue
					}
					cloudAgentCleanReferenceObject(entryMap, removed)
				}
				values = append(values, entry)
			}
			object[key] = values
		case string:
			if (strings.HasSuffix(key, "NodeId") || key == "primaryImageId" || key == "batchRootId") && removed[typed] {
				delete(object, key)
			}
		}
	}
}

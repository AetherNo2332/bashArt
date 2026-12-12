package canvas

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/model"
)

// CanvasOperationsRequest is the durable write envelope shared by the editor,
// Agent and media callbacks. MutationID is the retry identity: a lost response
// must be replayed with the same ID and payload.
type CanvasOperationsRequest struct {
	MutationID         string                  `json:"mutationId"`
	BaseRevision       *int64                  `json:"baseRevision,omitempty"`
	Operations         []CanvasOperation       `json:"operations"`
	EditProofs         []model.CanvasEditProof `json:"editProofs,omitempty"`
	ClientCapabilities []string                `json:"clientCapabilities,omitempty"`
}

var (
	ErrCanvasOperationConflict = errors.New("画布操作冲突")
	ErrCanvasObjectMissing     = errors.New("画布对象不存在")
)

type CanvasOperation struct {
	Type        string                     `json:"type"`
	ID          string                     `json:"id,omitempty"`
	Node        json.RawMessage            `json:"node,omitempty"`
	Connection  json.RawMessage            `json:"connection,omitempty"`
	Field       string                     `json:"field,omitempty"`
	Value       json.RawMessage            `json:"value,omitempty"`
	Patch       map[string]json.RawMessage `json:"patch,omitempty"`
	Before      map[string]json.RawMessage `json:"before,omitempty"`
	BeforeValue json.RawMessage            `json:"beforeValue,omitempty"`
	Expected    json.RawMessage            `json:"expected,omitempty"`
}

func CanvasOperationsDigest(req CanvasOperationsRequest) string {
	// A committed mutation remains replayable after its transient lease expires.
	req.EditProofs = nil
	// Client capabilities describe the caller, not the mutation payload. A retry
	// after a client upgrade must keep the same receipt identity.
	req.ClientCapabilities = nil
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// DiffCanvasDocuments turns a full document into object-scoped operations.
// Existing nodes are patched by leaf path so concurrent writers can merge
// unrelated fields without replacing an entire node.
func DiffCanvasDocuments(before, after map[string]any) []CanvasOperation {
	operations := make([]CanvasOperation, 0)
	beforeNodes := indexedCanvasObjects(before["nodes"])
	afterNodes := indexedCanvasObjects(after["nodes"])
	for _, node := range orderedCanvasObjects(after["nodes"]) {
		id := canvasString(node["id"])
		previous, exists := beforeNodes[id]
		if !exists {
			operations = append(operations, CanvasOperation{Type: "create_node", Node: jsonRawValue(node)})
			continue
		}
		patch, previousValues := diffCanvasObject(previous, node, "")
		if len(patch) > 0 {
			operations = append(operations, CanvasOperation{Type: "patch_node", ID: id, Patch: patch, Before: previousValues})
		}
	}
	for _, node := range orderedCanvasObjects(before["nodes"]) {
		id := canvasString(node["id"])
		if _, exists := afterNodes[id]; !exists {
			operations = append(operations, CanvasOperation{Type: "remove_node", ID: id, Expected: jsonRawValue(node)})
		}
	}
	operations = append(operations, diffCanvasConnectionsIfLegacy(before, after)...)
	for _, field := range capability.DocumentFields().Ordered() {
		if !jsonEqual(before[field], after[field]) {
			operations = append(operations, CanvasOperation{Type: "set_field", Field: field, Value: jsonRawValue(after[field]), BeforeValue: jsonRawValue(before[field])})
		}
	}
	return operations
}

func orderedCanvasObjects(value any) []map[string]any {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var values []map[string]any
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	return values
}

func indexedCanvasObjects(value any) map[string]map[string]any {
	result := map[string]map[string]any{}
	for _, item := range orderedCanvasObjects(value) {
		if id := canvasString(item["id"]); id != "" {
			result[id] = item
		}
	}
	return result
}

func canvasString(value any) string {
	text, _ := value.(string)
	return text
}

func diffCanvasObject(before, after map[string]any, prefix string) (map[string]json.RawMessage, map[string]json.RawMessage) {
	patch, previous := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		oldValue, oldExists := before[key]
		newValue, newExists := after[key]
		if oldExists && newExists {
			oldObject, oldOK := oldValue.(map[string]any)
			newObject, newOK := newValue.(map[string]any)
			if oldOK && newOK {
				nested, nestedBefore := diffCanvasObject(oldObject, newObject, path)
				for k, v := range nested {
					patch[k] = v
				}
				for k, v := range nestedBefore {
					previous[k] = v
				}
				continue
			}
			if jsonEqual(oldValue, newValue) {
				continue
			}
		}
		if oldExists {
			previous[path] = jsonRawValue(oldValue)
		} else {
			previous[path] = json.RawMessage("null")
		}
		if newExists {
			patch[path] = jsonRawValue(newValue)
		} else {
			patch[path] = json.RawMessage("null")
		}
	}
	return patch, previous
}

func setCanvasPath(target map[string]any, path string, raw json.RawMessage) error {
	parts := strings.Split(path, ".")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return errors.New("节点字段路径无效")
	}
	current := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	key := parts[len(parts)-1]
	if string(raw) == "null" {
		delete(current, key)
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	current[key] = value
	return nil
}

// canvasNodeBookkeepingFields 是节点顶层的写入簿记字段，补丁按后写覆盖，不参与冲突基线校验。
var canvasNodeBookkeepingFields = map[string]struct{}{"updatedAt": {}}

// canvasFieldGateRegistry 只消费 capability 的声明，写核不另建字段表。
var canvasFieldGateRegistry = capability.BuiltinRegistry()

// canvasFieldGateSystemPath 列出写核运行时必需的系统路径。它们不经过 Fields 白名单：
// id 仍由 immutable 检查单独拒绝，updatedAt 是服务端簿记，task* 与任务结果的
// 仲裁范围全部来自 capability.TaskRules() 声明。
func canvasFieldGateSystemPath(path string) bool {
	if path == "id" {
		return true
	}
	if _, bookkeeping := canvasNodeBookkeepingFields[path]; bookkeeping {
		return true
	}
	return isTaskResultPath(path) || canvasFieldGateTaskProgressPath(path)
}

// 服务端任务观察者还会写 progress；它与结果字段同属 capability 声明的运行时路径。
func canvasFieldGateTaskProgressPath(path string) bool {
	return path == capability.TaskRules().ProgressPath
}

func canvasFieldGateResolveDescriptorStrict(node map[string]any) (capability.Descriptor, error) {
	nodeType := canvasString(node["type"])
	if strings.TrimSpace(nodeType) == "" {
		return capability.Descriptor{}, canvasOperationConflict("节点缺少 type，字段门拒绝写入")
	}
	metadata, _ := node["metadata"].(map[string]any)
	workflowKind := ""
	if metadata != nil {
		workflowKind = canvasString(metadata["workflowKind"])
	}
	descriptor, ok := canvasFieldGateRegistry.ResolveNode(nodeType, workflowKind)
	if !ok {
		return capability.Descriptor{}, canvasOperationConflict("节点类型 %q 未注册，字段门拒绝写入", nodeType)
	}
	return descriptor, nil
}

// canvasFieldGateResolveDescriptor 是写核字段门的节点类型解析入口。生产路径始终使用
// 严格解析；测试可通过替换该变量钉住不同场景，不改变生产代码的裁决口径。
var canvasFieldGateResolveDescriptor = canvasFieldGateResolveDescriptorStrict

// canvasWritableFieldPath 按内核声明源判定 dotted path 是否可写。集合字段按父字段的
// Writable 放行，其 Element 声明的子路径（含递归前缀）视为该父字段的合法写入路径。
func canvasWritableFieldPath(fields capability.Fields, path string) bool {
	for _, field := range fields.Writable() {
		if field.Path == path {
			return true
		}
		if field.Kind == capability.KindCollection && strings.HasPrefix(path, field.Path+".") {
			rest := strings.TrimPrefix(path, field.Path+".")
			if canvasDeclaredElementPath(field.Element, rest) {
				return true
			}
		}
	}
	return false
}

func canvasDeclaredElementPath(fields capability.Fields, path string) bool {
	for _, field := range fields {
		if field.Path == path {
			return true
		}
		if field.Kind == capability.KindCollection && strings.HasPrefix(path, field.Path+".") {
			if canvasDeclaredElementPath(field.Element, strings.TrimPrefix(path, field.Path+".")) {
				return true
			}
		}
	}
	return false
}

func canvasFieldGateAllowsPath(node map[string]any, path string) error {
	if canvasFieldGateSystemPath(path) {
		return nil
	}
	descriptor, err := canvasFieldGateResolveDescriptor(node)
	if err != nil {
		return err
	}
	if !canvasWritableFieldPath(descriptor.Fields, path) {
		return canvasOperationConflict("节点字段 %q 未在 capability 中声明为可写", path)
	}
	return nil
}

// canvasTaskMergeEligible 是否允许任务时间戳/结果按声明的策略仲裁，完全由
// capability 声明与本次操作的 patch/before 推导，调用方无法用布尔参数改写。
func canvasTaskMergeEligible(node map[string]any, patch, before map[string]json.RawMessage) bool {
	return hasTaskIdentityFence(node, before) && taskTimestampPatchIsMergeable(patch, before)
}

// canvasFieldGateApplyPath 是字段门后的唯一补丁写入点。策略从 capability
// 声明解析：timestamp 字段声明 lww-timestamp 且任务围栏成立时走单调合并。
func canvasFieldGateApplyPath(node map[string]any, path string, raw json.RawMessage, patch, before map[string]json.RawMessage) error {
	if err := canvasFieldGateAllowsPath(node, path); err != nil {
		return err
	}
	rules := capability.TaskRules()
	if path == rules.TimestampPath && capability.TaskTimestampField().MergePolicy == capability.MergePolicyLWWTimestamp && canvasTaskMergeEligible(node, patch, before) {
		return mergeTimestampMonotonically(node, rules.TimestampPath, raw)
	}
	return setCanvasPath(node, path, raw)
}

func canvasOperationConflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCanvasOperationConflict, fmt.Sprintf(format, args...))
}

func canvasObjectMissing(id string) error {
	return fmt.Errorf("%w: 节点 %q 已删除，迟到更新未应用", ErrCanvasObjectMissing, id)
}

func canvasPathValue(target map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return nil, false
	}
	var current any = target
	for _, part := range parts {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		value, exists := object[part]
		if !exists {
			return nil, false
		}
		current = value
	}
	return current, true
}

func hasTaskIdentityFence(node map[string]any, before map[string]json.RawMessage) bool {
	rules := capability.TaskRules()
	raw, ok := before[rules.FencePath]
	if !ok {
		return false
	}
	var taskID string
	if json.Unmarshal(raw, &taskID) != nil || strings.TrimSpace(taskID) == "" {
		return false
	}
	actual, exists := canvasPathValue(node, rules.FencePath)
	currentTaskID, ok := actual.(string)
	return exists && ok && currentTaskID == taskID
}

func taskTimestampPatchIsMergeable(patch map[string]json.RawMessage, before map[string]json.RawMessage) bool {
	rules := capability.TaskRules()
	raw, ok := patch[rules.TimestampPath]
	if !ok || string(raw) == "null" {
		return false
	}
	var timestamp string
	if json.Unmarshal(raw, &timestamp) != nil || strings.TrimSpace(timestamp) == "" {
		return false
	}
	if _, hasFencePatch := patch[rules.FencePath]; hasFencePatch {
		return false
	}
	if _, hasWholeMetadataPatch := patch[rules.MetadataRoot()]; hasWholeMetadataPatch {
		return false
	}
	_, hasFenceBefore := before[rules.FencePath]
	return hasFenceBefore
}

// canvasPatchAlreadyApplied 判断补丁路径的当前值是否已等于目标值。
// 多个观察者或重放写入同一结果时按幂等收敛处理；只出现在 before 里的断言（如 taskId 围栏）不在 patch 中，仍严格校验。
func canvasPatchAlreadyApplied(node map[string]any, patch map[string]json.RawMessage, path string) bool {
	desired, ok := patch[path]
	if !ok {
		return false
	}
	actual, exists := canvasPathValue(node, path)
	return canvasExpectedValueMatches(actual, exists, desired)
}

// mergeTimestampMonotonically 实现 MergePolicyLWWTimestamp：RFC3339Nano 解析失败
// 或空串拒绝、旧时间戳不回退、同值幂等。具体路径由声明提供，不在这里写死。
func mergeTimestampMonotonically(node map[string]any, path string, raw json.RawMessage) error {
	var incoming string
	if err := json.Unmarshal(raw, &incoming); err != nil || strings.TrimSpace(incoming) == "" {
		return errors.New("任务更新时间无效")
	}
	incomingTime, err := time.Parse(time.RFC3339Nano, incoming)
	if err != nil {
		return errors.New("任务更新时间无效")
	}
	current, exists := canvasPathValue(node, path)
	if exists {
		currentText, ok := current.(string)
		if !ok {
			return errors.New("当前任务更新时间无效")
		}
		currentTime, err := time.Parse(time.RFC3339Nano, currentText)
		if err != nil {
			return errors.New("当前任务更新时间无效")
		}
		if !incomingTime.After(currentTime) {
			return nil
		}
	}
	return setCanvasPath(node, path, raw)
}

func canvasExpectedValueMatches(actual any, exists bool, expected json.RawMessage) bool {
	if len(expected) == 0 {
		return true
	}
	if string(expected) == "null" {
		return !exists || actual == nil
	}
	if !exists {
		return false
	}
	var expectedValue any
	if json.Unmarshal(expected, &expectedValue) != nil {
		return false
	}
	return jsonEqual(actual, expectedValue)
}

// canvasObjectExpectedMatches 比较整对象基线。顶层簿记字段（updatedAt）由服务端写入随时刷新，
// 与 patch_node 一样不参与比较，否则 Agent 或生成回写碰过的节点会让删除、连线更新整笔冲突。
func canvasObjectExpectedMatches(actual map[string]any, expected json.RawMessage) bool {
	if len(expected) == 0 {
		return true
	}
	var expectedValue map[string]any
	if json.Unmarshal(expected, &expectedValue) != nil {
		return false
	}
	return jsonEqual(withoutCanvasBookkeeping(actual), withoutCanvasBookkeeping(expectedValue))
}

func withoutCanvasBookkeeping(object map[string]any) map[string]any {
	result := make(map[string]any, len(object))
	for key, value := range object {
		if _, bookkeeping := canvasNodeBookkeepingFields[key]; !bookkeeping {
			result[key] = value
		}
	}
	return result
}

func applyCanvasOperations(payload map[string]json.RawMessage, operations []CanvasOperation) error {
	nodes := orderedCanvasObjects(rawJSON(payload["nodes"]))
	connections := orderedCanvasObjects(rawJSON(payload["connections"]))
	for _, op := range operations {
		switch op.Type {
		case "create_node":
			var node map[string]any
			if err := json.Unmarshal(op.Node, &node); err != nil || canvasString(node["id"]) == "" {
				return fmt.Errorf("节点操作缺少有效节点")
			}
			id := canvasString(node["id"])
			if index := indexOfCanvasObject(nodes, id); index >= 0 {
				// 同一节点已按相同内容存在（重放或另一端已提交同一结果）时幂等通过，不覆盖任何内容。
				if canvasObjectExpectedMatches(nodes[index], op.Node) {
					continue
				}
				return canvasOperationConflict("节点 %q 已存在，显式新增不能覆盖已有节点", id)
			}
			nodes = append(nodes, node)
		case "patch_node":
			if strings.TrimSpace(op.ID) == "" {
				return fmt.Errorf("节点补丁缺少 ID")
			}
			if len(op.Patch) == 0 || len(op.Before) == 0 {
				return fmt.Errorf("节点补丁缺少字段基线")
			}
			index := indexOfCanvasObject(nodes, op.ID)
			if index < 0 {
				return canvasObjectMissing(op.ID)
			}
			taskMerge := canvasTaskMergeEligible(nodes[index], op.Patch, op.Before)
			rules := capability.TaskRules()
			resultPolicy := capability.TaskResultField().MergePolicy == capability.MergePolicyTaskFence
			for path, expected := range op.Before {
				if path == "id" {
					return fmt.Errorf("节点 ID 不可修改")
				}
				// updatedAt 只是写入簿记，服务端（Agent/生成回写）会随时刷新它；
				// 用它做基线会让任何被服务端触碰过的节点永久拒绝用户保存。
				if _, bookkeeping := canvasNodeBookkeepingFields[path]; bookkeeping {
					continue
				}
				// Task timestamps and results are produced by independent observers.
				// When the declared task fence holds, newer results skip the CAS
				// baseline instead of treating observer order as a content conflict.
				if taskMerge && (path == rules.TimestampPath || (resultPolicy && taskResultPatchIsNewer(nodes[index], op.Patch) && isTaskResultPath(path))) {
					continue
				}
				actual, exists := canvasPathValue(nodes[index], path)
				if !canvasExpectedValueMatches(actual, exists, expected) {
					if canvasPatchAlreadyApplied(nodes[index], op.Patch, path) {
						continue
					}
					return canvasOperationConflict("节点 %q 的字段 %q 已被其他写入修改", op.ID, path)
				}
			}
			keys := make([]string, 0, len(op.Patch))
			for key := range op.Patch {
				if key == "id" {
					return fmt.Errorf("节点 ID 不可修改")
				}
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, path := range keys {
				if err := canvasFieldGateApplyPath(nodes[index], path, op.Patch[path], op.Patch, op.Before); err != nil {
					return err
				}
			}
		case "remove_node":
			if strings.TrimSpace(op.ID) == "" {
				return fmt.Errorf("删除节点缺少 ID")
			}
			if len(op.Expected) == 0 {
				return fmt.Errorf("删除节点缺少对象基线")
			}
			index := indexOfCanvasObject(nodes, op.ID)
			if index < 0 {
				continue
			}
			if !canvasObjectExpectedMatches(nodes[index], op.Expected) {
				return canvasOperationConflict("节点 %q 已被其他写入修改，拒绝删除", op.ID)
			}
			nodes = append(nodes[:index], nodes[index+1:]...)
			next := connections[:0]
			for _, edge := range connections {
				if canvasString(edge["fromNodeId"]) != op.ID && canvasString(edge["toNodeId"]) != op.ID {
					next = append(next, edge)
				}
			}
			connections = next
		case "create_connection":
			var edge map[string]any
			if err := json.Unmarshal(op.Connection, &edge); err != nil || canvasString(edge["id"]) == "" {
				return fmt.Errorf("连线操作缺少有效连线")
			}
			fromID := canvasString(edge["fromNodeId"])
			toID := canvasString(edge["toNodeId"])
			if fromID == "" || toID == "" || indexOfCanvasObject(nodes, fromID) < 0 || indexOfCanvasObject(nodes, toID) < 0 {
				return fmt.Errorf("连线端点节点不存在")
			}
			id := canvasString(edge["id"])
			if index := indexOfCanvasObject(connections, id); index >= 0 {
				if canvasObjectExpectedMatches(connections[index], op.Connection) {
					continue
				}
				return canvasOperationConflict("连线 %q 已存在，显式新增不能覆盖已有连线", id)
			}
			connections = append(connections, edge)
		case "update_connection":
			var edge map[string]any
			if err := json.Unmarshal(op.Connection, &edge); err != nil || canvasString(edge["id"]) == "" {
				return fmt.Errorf("连线更新操作缺少有效连线")
			}
			if strings.TrimSpace(op.ID) == "" || op.ID != canvasString(edge["id"]) {
				return fmt.Errorf("连线操作 ID 与对象 ID 不一致")
			}
			if len(op.Expected) == 0 {
				return fmt.Errorf("连线更新缺少对象基线")
			}
			fromID := canvasString(edge["fromNodeId"])
			toID := canvasString(edge["toNodeId"])
			if fromID == "" || toID == "" || indexOfCanvasObject(nodes, fromID) < 0 || indexOfCanvasObject(nodes, toID) < 0 {
				return fmt.Errorf("连线端点节点不存在")
			}
			index := indexOfCanvasObject(connections, op.ID)
			if index < 0 {
				return canvasObjectMissing("连线 " + op.ID)
			}
			if !canvasObjectExpectedMatches(connections[index], op.Expected) && !canvasObjectExpectedMatches(connections[index], op.Connection) {
				return canvasOperationConflict("连线 %q 已被其他写入修改，拒绝覆盖", op.ID)
			}
			connections[index] = edge
		case "remove_connection":
			if strings.TrimSpace(op.ID) == "" {
				return fmt.Errorf("删除连线缺少 ID")
			}
			if len(op.Expected) == 0 {
				return fmt.Errorf("删除连线缺少对象基线")
			}
			index := indexOfCanvasObject(connections, op.ID)
			if index < 0 {
				continue
			}
			if !canvasObjectExpectedMatches(connections[index], op.Expected) {
				return canvasOperationConflict("连线 %q 已被其他写入修改，拒绝删除", op.ID)
			}
			connections = append(connections[:index], connections[index+1:]...)
		case "set_field":
			if !allowedCanvasOperationField(op.Field) {
				return fmt.Errorf("不支持的画布字段操作: 字段 %q", op.Field)
			}
			// Older clients serialized an undefined optional field by omitting the
			// property entirely. Treat that wire form as JSON null so the original
			// mutation ID and payload can be replayed safely after an upgrade. The
			// expected-value check below still rejects the write when the server
			// field is present, so this compatibility path cannot overwrite a value.
			fieldSpec, _ := capability.DocumentField(op.Field)
			value := op.Value
			if len(value) == 0 {
				if !fieldSpec.Optional {
					return fmt.Errorf("画布字段操作缺少 value: 字段 %q", op.Field)
				}
				value = json.RawMessage("null")
			}
			beforeValue := op.BeforeValue
			if len(beforeValue) == 0 {
				if !fieldSpec.Optional {
					return fmt.Errorf("画布字段操作缺少 beforeValue: 字段 %q", op.Field)
				}
				beforeValue = json.RawMessage("null")
			}
			current, exists := rawJSON(payload[op.Field]), payload[op.Field] != nil
			// high-water 字段按声明做 per-prefix max；未声明字段继续整值 CAS。
			// 重放仍由 mutationId/receipt 负责，不被 max merge 掩盖。
			if err := applyCanvasSetField(payload, fieldSpec, value, beforeValue, current, exists); err != nil {
				return err
			}

		default:
			return fmt.Errorf("不支持的画布操作")
		}
	}
	payload["nodes"], _ = json.Marshal(nodes)
	payload["connections"], _ = json.Marshal(connections)
	return nil
}

func rawJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return []any{}
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return []any{}
	}
	return value
}

func jsonRawValue(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

func jsonEqual(left, right any) bool { return reflect.DeepEqual(left, right) }

func indexOfCanvasObject(items []map[string]any, id string) int {
	for i, item := range items {
		if canvasString(item["id"]) == id {
			return i
		}
	}
	return -1
}

func allowedCanvasOperationField(field string) bool {
	_, declared := capability.DocumentField(field)
	return declared
}

func allowedCreateCanvasOperationField(field string) bool {
	return field == "referenceFieldsVersion" || allowedCanvasOperationField(field)
}

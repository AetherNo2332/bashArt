package commands

// 冻结代码 · N7（2026-12-10）：ProjectStrict / ProjectFromAssembly / ProjectHistory
// 构成“后端 git 式多粒度历史重放”的投影链，用户已裁决只记录、不重放。ActionJSON
// 在生产写路径只 append-only 落库（document_commit.go），不触发本文件任何投影；
// 撤销与前进是前端有界 patch 栈（libtv 模式，默认 50 步、超窗固化），不是后端
// 无界重放。禁止把本文件接进生产写核（service.go / document_commit.go）或撤销 API。
// 唯一保留的消费者是 P5 历史快照抽屉经 history_replay_adapter.go 的只读回看，
// 以及既有单测；保留只读语义，不新增写入或新路由。
// 裁决依据：docs/design/canvas-field-native-write-design-2026-12-09.md §7.2、§7.5、
// §8 N7、§11.4；docs/design/canvas-unified-action-behavior-module-design-2026-12-09.md §7 U5。

import (
	"encoding/json"
	"fmt"

	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/model"
)

// ProjectStrict 是 Project 的严格版本：先复用既有 ApplyChanges 应用回执变更，
// 再把字段行意图投影到独立副本。它只做读侧复核，不产生任何数据库写入。
func ProjectStrict(b Document, e EffectSet) (Document, error) {
	next, err := ApplyChanges(b, e.Receipt.Changes)
	if err != nil {
		return nil, err
	}
	if e.InteractionOnly {
		return next, nil
	}
	for _, row := range e.FieldRows {
		if err = applyEffectRow(next, row); err != nil {
			return nil, err
		}
	}
	return next, nil
}

func applyEffectRow(doc Document, row FieldRowMutation) error {
	kind, id, err := effectEntityID(row.EntityKey)
	if err != nil {
		return err
	}
	if kind == "order" {
		var order []string
		if err = json.Unmarshal([]byte(row.ValueJSON), &order); err != nil {
			return err
		}
		doc[id] = reorderProjection(doc[id], order)
		return nil
	}
	target, err := projectionEntity(doc, kind, id)
	if err != nil {
		return err
	}
	parts, err := fieldsource.DecodePath(row.Path)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		return replaceProjectionEntity(target, row)
	}
	if row.Deleted {
		deleteNestedValue(target, parts)
		return nil
	}
	var value any
	if err = json.Unmarshal([]byte(row.ValueJSON), &value); err != nil {
		return err
	}
	setNestedValue(target, parts, value)
	return nil
}

func replaceProjectionEntity(target map[string]any, row FieldRowMutation) error {
	if row.Deleted {
		for key := range target {
			delete(target, key)
		}
		return nil
	}
	var value any
	if err := json.Unmarshal([]byte(row.ValueJSON), &value); err != nil {
		return err
	}
	object, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("effect row %q root value must be object", row.EntityKey)
	}
	for key := range target {
		delete(target, key)
	}
	for key, item := range object {
		target[key] = item
	}
	return nil
}

func projectionEntity(doc Document, kind, id string) (map[string]any, error) {
	if kind == "project" {
		return doc, nil
	}
	field := "nodes"
	if kind == "connection" {
		field = "connections"
	}
	items, _ := fieldsource.ObjectSlice(doc[field])
	for _, item := range items {
		if object, ok := item.(map[string]any); ok && text(object["id"]) == id {
			return object, nil
		}
	}
	created := map[string]any{"id": id}
	doc[field] = append(items, created)
	return created, nil
}

func reorderProjection(raw any, order []string) any {
	items, _ := fieldsource.ObjectSlice(raw)
	byID := make(map[string]any, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			byID[text(object["id"])] = object
		}
	}
	out := make([]any, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, id := range order {
		if item, ok := byID[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, item)
		}
	}
	for _, item := range items {
		id := projectionItemID(item)
		if !seen[id] {
			seen[id] = true
			out = append(out, item)
		}
	}
	return out
}

func projectionItemID(item any) string {
	if object, ok := item.(map[string]any); ok {
		return text(object["id"])
	}
	return ""
}

func setNestedValue(target map[string]any, parts []string, value any) {
	current := target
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

func deleteNestedValue(target map[string]any, parts []string) {
	current := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			return
		}
		current = next
	}
	delete(current, parts[len(parts)-1])
}

// ProjectFromAssembly 用 fieldsource.AssembleDocument 组装基线再叠加 effects，
// 供历史读与 D2 消费链共用；不新增真相表，也不落整份 PayloadJSON。
func ProjectFromAssembly(entities []model.CanvasEntity, fields []model.CanvasField, effects []EffectSet) (Document, error) {
	assembled, err := fieldsource.AssembleDocument(entities, fields)
	if err != nil {
		return nil, err
	}
	doc := Document(assembled)
	for _, effect := range effects {
		if doc, err = ProjectStrict(doc, effect); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

// ProjectHistory 是历史重放骨架：按 ActionJSON 还原 Action，经同一套
// Apply/Project 语义重算。U1 降级规则：旧行没有 ActionJSON 时跳过（Receipt
// 不是意图，不可反推字段操作），待 P2 补齐日志后再完整重放。
func ProjectHistory(baseline Document, events []ActionEvent) (Document, error) {
	doc := baseline
	for _, event := range events {
		if event.ActionJSON == "" {
			continue
		}
		var action Action
		if err := json.Unmarshal([]byte(event.ActionJSON), &action); err != nil {
			return nil, err
		}
		effect, err := Apply(action, doc)
		if err != nil {
			return nil, err
		}
		if doc, err = ProjectStrict(doc, effect); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

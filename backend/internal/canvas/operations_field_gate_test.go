package canvas

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"yingce/backend/internal/canvas/capability"
)

// 既有 operations 测试的部分 fixture 是无 type 节点。测试专用 descriptor 只给这些
// fixture 提供白名单；生产路径仍由 canvasFieldGateResolveDescriptorStrict 严格拒绝
// 缺失/unknown type，不引入任何生产兼容层。
var legacyFieldGateRegistry = func() *capability.Registry {
	descriptor := capability.Descriptor{
		Type: "field-gate-test-legacy", Version: "1", Label: "字段门测试遗留节点",
		DefaultWidth: 1, DefaultHeight: 1, InputKind: "text", CanUpdate: true,
		PatchFields: map[string]capability.PatchField{
			"title": {Path: "title", Kind: "string", Label: "标题", Order: 1},
		},
		Fields: capability.Fields{
			"title":           {Path: "title", Kind: capability.KindString, Label: "标题", Order: 1, Writable: true},
			"legacyTitle":     {Path: "metadata.title", Kind: capability.KindString, Label: "节点标题", Order: 2, Writable: true},
			"prompt":          {Path: "metadata.prompt", Kind: capability.KindString, Label: "提示词", Order: 3, Writable: true},
			"composerContent": {Path: "metadata.composerContent", Kind: capability.KindString, Label: "下一版提示词", Order: 4, Writable: true},
			"positionX":       {Path: "position.x", Kind: capability.KindNumber, Label: "X 坐标", Order: 5, Writable: true},
			"positionY":       {Path: "position.y", Kind: capability.KindNumber, Label: "Y 坐标", Order: 6, Writable: true},
		},
	}
	registry, err := capability.NewRegistry([]capability.Descriptor{descriptor})
	if err != nil {
		panic(err)
	}
	return registry
}()

func TestMain(m *testing.M) {
	original := canvasFieldGateResolveDescriptor
	canvasFieldGateResolveDescriptor = func(node map[string]any) (capability.Descriptor, error) {
		if strings.TrimSpace(canvasString(node["type"])) == "" {
			descriptor, ok := legacyFieldGateRegistry.Resolve("field-gate-test-legacy")
			if !ok {
				return capability.Descriptor{}, canvasOperationConflict("测试字段门 descriptor 缺失")
			}
			return descriptor, nil
		}
		return canvasFieldGateResolveDescriptorStrict(node)
	}
	code := m.Run()
	canvasFieldGateResolveDescriptor = original
	os.Exit(code)
}

func withStrictFieldGate(t *testing.T) {
	t.Helper()
	previous := canvasFieldGateResolveDescriptor
	canvasFieldGateResolveDescriptor = canvasFieldGateResolveDescriptorStrict
	t.Cleanup(func() { canvasFieldGateResolveDescriptor = previous })
}

func fieldGateNode(nodeType string) map[string]any {
	return map[string]any{"id": "node", "type": nodeType, "metadata": map[string]any{}}
}

func fieldGateRaw(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

func fieldGatePayload(t *testing.T, node map[string]any) map[string]json.RawMessage {
	t.Helper()
	nodes := []map[string]any{node}
	return map[string]json.RawMessage{
		"nodes":       fieldGateRaw(nodes),
		"connections": json.RawMessage(`[]`),
	}
}

func fieldGateApply(payload map[string]json.RawMessage, patch, before map[string]json.RawMessage) error {
	return applyCanvasOperations(payload, []CanvasOperation{{
		Type: "patch_node", ID: "node", Patch: patch, Before: before,
	}})
}

func fieldGatePayloadNode(t *testing.T, payload map[string]json.RawMessage) map[string]any {
	t.Helper()
	var nodes []map[string]any
	if err := json.Unmarshal(payload["nodes"], &nodes); err != nil || len(nodes) == 0 {
		t.Fatalf("decode payload nodes: %v", err)
	}
	return nodes[0]
}

func TestBuiltinFieldGateUsesWritablePathsOnly(t *testing.T) {
	withStrictFieldGate(t)
	registry := capability.BuiltinRegistry()
	descriptors := registry.List()
	if len(descriptors) == 0 {
		t.Fatal("builtin registry is empty")
	}
	for _, descriptor := range descriptors {
		writable := descriptor.Fields.Writable()
		if len(writable) == 0 {
			t.Errorf("descriptor %q has no writable field", descriptor.Type)
		}
		seen := map[string]string{}
		for key, field := range writable {
			if field.Path == "" {
				t.Errorf("descriptor %q field %q has empty path", descriptor.Type, key)
			}
			if previous, exists := seen[field.Path]; exists {
				t.Errorf("descriptor %q writable path %q duplicated by %q and %q", descriptor.Type, field.Path, previous, key)
			}
			seen[field.Path] = key
		}
		node := fieldGateNode(descriptor.Type)
		if descriptor.Variant != nil {
			node = fieldGateNode(descriptor.Variant.BaseType)
			metadata, _ := node["metadata"].(map[string]any)
			metadata["workflowKind"] = descriptor.Variant.WorkflowKind
		}
		for _, field := range writable {
			if err := canvasFieldGateAllowsPath(node, field.Path); err != nil {
				t.Errorf("descriptor %q writable path %q rejected: %v", descriptor.Type, field.Path, err)
			}
		}
		if err := canvasFieldGateAllowsPath(node, "metadata.fieldGateUnknown"); !errors.Is(err, ErrCanvasOperationConflict) {
			t.Errorf("descriptor %q accepted unknown path: %v", descriptor.Type, err)
		}
	}
}

func TestFieldGateTypicalBuiltinDecisions(t *testing.T) {
	withStrictFieldGate(t)
	cases := []struct {
		name     string
		nodeType string
		path     string
		allow    bool
	}{
		{"text title", "text", "title", true},
		{"text composer", "text", "metadata.composerContent", true},
		{"text locked readonly", "text", "metadata.locked", false},
		{"text unknown", "text", "metadata.fieldGateUnknown", false},
		{"image composer", "image", "metadata.composerContent", true},
		{"image locked readonly", "image", "metadata.locked", false},
		{"image unknown", "image", "metadata.fieldGateUnknown", false},
		{"shortplay asset appearance", "shortplay-asset", "metadata.shortplayAssetAppearance", true},
		{"shortplay asset id readonly", "shortplay-asset", "metadata.shortplayAssetId", false},
		{"shortplay asset locked readonly", "shortplay-asset", "metadata.locked", false},
		{"shortplay asset unknown", "shortplay-asset", "metadata.fieldGateUnknown", false},
		{"collection element declared", "chart", "metadata.inputBindings.role", true},
		{"collection element unknown", "chart", "metadata.inputBindings.fieldGateUnknown", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := canvasFieldGateAllowsPath(fieldGateNode(tc.nodeType), tc.path)
			if tc.allow && err != nil {
				t.Fatalf("path %q should be allowed: %v", tc.path, err)
			}
			if !tc.allow && !errors.Is(err, ErrCanvasOperationConflict) {
				t.Fatalf("path %q should be rejected as conflict: %v", tc.path, err)
			}
		})
	}
}

func TestFieldGateApplyAllowsWritableAndRejectsOthers(t *testing.T) {
	withStrictFieldGate(t)
	t.Run("writable field applied", func(t *testing.T) {
		node := fieldGateNode("text")
		node["title"] = "旧标题"
		payload := fieldGatePayload(t, node)
		err := fieldGateApply(payload,
			map[string]json.RawMessage{"title": fieldGateRaw("新标题")},
			map[string]json.RawMessage{"title": fieldGateRaw("旧标题")})
		if err != nil {
			t.Fatalf("writable field rejected: %v", err)
		}
		if got := fieldGatePayloadNode(t, payload)["title"]; got != "新标题" {
			t.Fatalf("title = %v, want 新标题", got)
		}
	})
	for name, path := range map[string]string{
		"readonly field": "metadata.locked",
		"unknown field":  "metadata.fieldGateUnknown",
	} {
		t.Run(name, func(t *testing.T) {
			payload := fieldGatePayload(t, fieldGateNode("text"))
			err := fieldGateApply(payload,
				map[string]json.RawMessage{path: fieldGateRaw(true)},
				map[string]json.RawMessage{path: fieldGateRaw(nil)})
			if !errors.Is(err, ErrCanvasOperationConflict) {
				t.Fatalf("path %q should be rejected as conflict: %v", path, err)
			}
			if _, exists := canvasPathValue(fieldGatePayloadNode(t, payload), path); exists {
				t.Fatalf("rejected path %q was written", path)
			}
		})
	}
}

func TestFieldGateSystemExceptionsRemainAllowed(t *testing.T) {
	withStrictFieldGate(t)
	node := map[string]any{
		"id": "node", "type": "text", "updatedAt": "client-old",
		"metadata": map[string]any{
			"taskId": "task-1", "taskUpdatedAt": "2026-04-01T00:00:01Z",
			"content": "old", "status": "running", "progress": float64(10),
		},
	}
	for _, path := range []string{
		"id", "updatedAt", "metadata.taskId", "metadata.taskUpdatedAt",
		"metadata.taskStatus", "metadata.content", "metadata.status",
		"metadata.storageKey", "metadata.assetId", "metadata.richText", "metadata.progress",
	} {
		if err := canvasFieldGateAllowsPath(node, path); err != nil {
			t.Errorf("system path %q rejected: %v", path, err)
		}
	}

	t.Run("bookkeeping still bypasses stale baseline", func(t *testing.T) {
		payload := fieldGatePayload(t, fieldGateNode("text"))
		err := fieldGateApply(payload,
			map[string]json.RawMessage{"updatedAt": fieldGateRaw("client-new")},
			map[string]json.RawMessage{"updatedAt": fieldGateRaw("client-old")})
		if err != nil {
			t.Fatalf("updatedAt exception rejected: %v", err)
		}
		if got := fieldGatePayloadNode(t, payload)["updatedAt"]; got != "client-new" {
			t.Fatalf("updatedAt = %v, want client-new", got)
		}
	})

	t.Run("task result merge survives field gate", func(t *testing.T) {
		freshNode := map[string]any{
			"id": "node", "type": "text",
			"metadata": map[string]any{
				"taskId": "task-1", "taskUpdatedAt": "2026-04-01T00:00:02Z",
				"content": "old", "status": "running", "progress": float64(10),
			},
		}
		payload := fieldGatePayload(t, freshNode)
		patch := map[string]json.RawMessage{
			"metadata.taskUpdatedAt": fieldGateRaw("2026-04-01T00:00:03Z"),
			"metadata.taskStatus":    fieldGateRaw("succeeded"),
			"metadata.content":       fieldGateRaw("new"),
			"metadata.progress":      fieldGateRaw(100),
		}
		before := map[string]json.RawMessage{
			"metadata.taskId":        fieldGateRaw("task-1"),
			"metadata.taskUpdatedAt": fieldGateRaw("2026-04-01T00:00:01Z"),
			"metadata.taskStatus":    fieldGateRaw("running"),
			"metadata.content":       fieldGateRaw("old"),
			"metadata.progress":      fieldGateRaw(10),
		}
		if err := fieldGateApply(payload, patch, before); err != nil {
			t.Fatalf("task result merge rejected: %v", err)
		}
		metadata, _ := fieldGatePayloadNode(t, payload)["metadata"].(map[string]any)
		if metadata["taskUpdatedAt"] != "2026-04-01T00:00:03Z" || metadata["content"] != "new" || metadata["progress"] != float64(100) {
			t.Fatalf("task result not merged: %+v", metadata)
		}
		// 旧观察者时间戳仍不能回滚较新的任务时间。
		staleNode := map[string]any{
			"id": "node", "type": "text",
			"metadata": map[string]any{"taskId": "task-1", "taskUpdatedAt": "2026-04-01T00:00:03Z"},
		}
		stale := fieldGatePayload(t, staleNode)
		staleBefore := map[string]json.RawMessage{
			"metadata.taskId":        fieldGateRaw("task-1"),
			"metadata.taskUpdatedAt": fieldGateRaw("2026-04-01T00:00:01Z"),
		}
		if err := fieldGateApply(stale, map[string]json.RawMessage{
			"metadata.taskUpdatedAt": fieldGateRaw("2026-04-01T00:00:02Z"),
		}, staleBefore); err != nil {
			t.Fatalf("stale task timestamp rejected: %v", err)
		}
		staleMetadata, _ := fieldGatePayloadNode(t, stale)["metadata"].(map[string]any)
		if got := staleMetadata["taskUpdatedAt"]; got != "2026-04-01T00:00:03Z" {
			t.Fatalf("task time regressed: %v", got)
		}
	})
}

func TestFieldGateKeepsCASConflictSemantics(t *testing.T) {
	withStrictFieldGate(t)
	node := fieldGateNode("text")
	node["title"] = "current"
	payload := fieldGatePayload(t, node)
	err := fieldGateApply(payload,
		map[string]json.RawMessage{"title": fieldGateRaw("new")},
		map[string]json.RawMessage{"title": fieldGateRaw("stale")})
	if !errors.Is(err, ErrCanvasOperationConflict) || !strings.Contains(err.Error(), "已被其他写入修改") {
		t.Fatalf("stale writable field error = %v, want CAS conflict", err)
	}
}

func TestFieldGateRejectsMissingOrUnknownNodeType(t *testing.T) {
	withStrictFieldGate(t)
	for name, node := range map[string]map[string]any{
		"missing type": fieldGateNode(""),
		"unknown type": fieldGateNode("field-gate-not-registered"),
	} {
		t.Run(name, func(t *testing.T) {
			delete(node, "type")
			if name == "unknown type" {
				node["type"] = "field-gate-unknown"
			}
			err := canvasFieldGateAllowsPath(node, "title")
			if !errors.Is(err, ErrCanvasOperationConflict) {
				t.Fatalf("node without usable type should be rejected: %v", err)
			}
			if !strings.Contains(err.Error(), "字段门") {
				t.Fatalf("error should describe field gate: %v", err)
			}
		})
	}
}

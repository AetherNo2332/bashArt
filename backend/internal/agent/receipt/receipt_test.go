package receipt

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWriteFamilyKeepsOnlyDoneAndRequiredIDs(t *testing.T) {
	registry := DefaultRegistry()
	value := map[string]any{
		"nodeId": "image-7", "summary": "已修改正文", "output": strings.Repeat("x", 2000),
		"previewOmitted": true, "applied": true,
	}
	projected := registry.Project("canvas_apply_ops", value).(map[string]any)
	if projected["done"] != true || projected["nodeId"] != "image-7" {
		t.Fatalf("写工具成功只回 done + 必要 ID：%+v", projected)
	}
	for _, key := range []string{"summary", "output", "applied", "previewOmitted"} {
		if _, ok := projected[key]; ok {
			t.Fatalf("写工具成功回执残留 %q：%+v", key, projected)
		}
	}
	if raw, _ := json.Marshal(projected); len(raw) > 160 {
		t.Fatalf("写工具成功回执超出长度预算：%d bytes %s", len(raw), raw)
	}
}

func TestWriteFamilyFailureKeepsOnlyShortError(t *testing.T) {
	projected := DefaultRegistry().Project("canvas_bind_asset", map[string]any{
		"error": "没有可撤销的变更", "errorClass": "state_conflict", "requiredAction": "reread",
		"guidance": strings.Repeat("长引导", 100),
	}).(map[string]any)
	if projected["err"] != "没有可撤销的变更" {
		t.Fatalf("写工具失败只回短因：%+v", projected)
	}
	if len(projected) != 1 {
		t.Fatalf("写工具失败回执不应携带分类/引导：%+v", projected)
	}
}

func TestCompoundReceiptKeepsOutputButAnchorsFirstError(t *testing.T) {
	success := map[string]any{"output": "line1\nline2", "steps": []any{map[string]any{"status": "ok"}}}
	projected := DefaultRegistry().Project("canvas", success).(map[string]any)
	if projected["output"] != "line1\nline2" {
		t.Fatalf("复合命令成功保留读取输出：%+v", projected)
	}

	failed := map[string]any{
		"output": "", "steps": []any{
			map[string]any{"command": "cat a.txt", "status": "ok"},
			map[string]any{"command": "edit b.txt x", "status": "error", "error": "字段只读"},
		},
		"error": "字段只读",
	}
	anchored := DefaultRegistry().Project("canvas", failed).(map[string]any)
	if anchored["err"] != "字段只读" || anchored["stepIndex"] != 2 || anchored["step"] != "edit b.txt x" {
		t.Fatalf("复合命令失败缺少首错步锚点：%+v", anchored)
	}
	if raw, _ := json.Marshal(anchored); len(raw) > 600 {
		t.Fatalf("复合失败回执超出长度预算：%d bytes", len(raw))
	}
}

func TestMinimalDoneKeepsOnlyWhitelistedIDs(t *testing.T) {
	done := MinimalDone(map[string]any{
		"nodeId": "image-7", "batchId": "batch-1", "createdNodeIds": []any{"n1", "n2"},
		"summary": "不应出现", "taskId": "",
	})
	if done.NodeID != "image-7" || done.BatchID != "batch-1" || done.TaskID != "" {
		t.Fatalf("MinimalDone() = %+v", done)
	}
	if len(done.NodeIDs) != 2 || done.NodeIDs[1] != "n2" {
		t.Fatalf("MinimalDone() node IDs = %v", done.NodeIDs)
	}
}

func TestProjectFieldsSplitsEnvelope(t *testing.T) {
	envelope := FieldEnvelope{Marker: "@@fields@@", MaxRunes: 6}
	output := "line 1\n@@fields@@{\"fields\":[{\"name\":\"content.txt\",\"explicit\":true},{\"name\":\"title\",\"value\":\"drop\"},{\"name\":\"style.txt\",\"value\":\"a long default value\"}]}\nline 2"
	projected := ProjectFields(output, envelope)
	if strings.Contains(projected.Output, envelope.Marker) || projected.Output != "line 1\nline 2" {
		t.Fatalf("ProjectFields() output = %q", projected.Output)
	}
	if len(projected.Written) != 1 || projected.Written[0] != "content.txt" {
		t.Fatalf("ProjectFields() written = %v", projected.Written)
	}
	if len(projected.Defaults) != 1 || !strings.HasPrefix(projected.Defaults[0], "style.txt=a long...") {
		t.Fatalf("ProjectFields() defaults = %v", projected.Defaults)
	}
}

func TestHasEnvelopeFindsNestedMarker(t *testing.T) {
	value := map[string]any{"steps": []any{map[string]any{"output": "x @@fields@@ {}"}}}
	if !HasEnvelope(value, "@@fields@@") {
		t.Fatal("nested envelope not detected")
	}
	if HasEnvelope(value, "") || HasEnvelope("plain", "@@fields@@") {
		t.Fatal("HasEnvelope() false positive")
	}
}
